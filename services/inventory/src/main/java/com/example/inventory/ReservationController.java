package com.example.inventory;

import com.example.inventory.entity.ReservationEntity;
import com.example.inventory.entity.StockEntity;
import com.example.inventory.repository.ReservationRepository;
import com.example.inventory.repository.StockRepository;
import com.fasterxml.jackson.core.JsonProcessingException;
import com.fasterxml.jackson.core.type.TypeReference;
import com.fasterxml.jackson.databind.ObjectMapper;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.ResponseEntity;
import org.springframework.transaction.annotation.Transactional;
import org.springframework.web.bind.annotation.*;

import java.util.List;
import java.util.Map;
import java.util.Optional;
import java.util.UUID;

@RestController
public class ReservationController {

    private static final Logger log = LoggerFactory.getLogger(ReservationController.class);

    // ── Models ─────────────────────────────────────────────────────────────

    record ReservationItem(String sku, int quantity) {}

    record CreateReservationRequest(String orderId, List<ReservationItem> items) {}

    // ── Dependencies ───────────────────────────────────────────────────────

    private final StockRepository stockRepository;
    private final ReservationRepository reservationRepository;
    private final ObjectMapper objectMapper;

    public ReservationController(StockRepository stockRepository,
                                 ReservationRepository reservationRepository,
                                 ObjectMapper objectMapper) {
        this.stockRepository = stockRepository;
        this.reservationRepository = reservationRepository;
        this.objectMapper = objectMapper;
    }

    // ── POST /reservations ─────────────────────────────────────────────────

    @PostMapping("/reservations")
    @Transactional
    public ResponseEntity<?> createReservation(
            @RequestHeader("Idempotency-Key") String idempotencyKey,
            @RequestBody CreateReservationRequest req) {

        if (req.orderId() == null || req.items() == null || req.items().isEmpty()) {
            return ResponseEntity.badRequest().body(Map.of("message", "orderId and items are required"));
        }

        Optional<ReservationEntity> existing = reservationRepository.findByIdempotencyKey(idempotencyKey);
        if (existing.isPresent()) {
            ReservationEntity e = existing.get();
            log.info("[inventory] duplicate idempotency-key={} reservationId={}", idempotencyKey, e.getReservationId());
            return ResponseEntity.status(409).body(Map.of("message",
                "Duplicate Idempotency-Key; reservation " + e.getReservationId() + " already exists"));
        }

        log.info("[inventory] POST /reservations orderId={} items={}", req.orderId(), req.items().size());

        // Validate and lock all SKUs first
        for (var item : req.items()) {
            Optional<StockEntity> stockOpt = stockRepository.findBySkuForUpdate(item.sku());
            if (stockOpt.isEmpty()) {
                log.warn("[inventory] unknown sku={}", item.sku());
                return ResponseEntity.status(422).body(Map.of("message", "Unknown SKU: " + item.sku()));
            }
            StockEntity stock = stockOpt.get();
            if (stock.getAvailableQty() < item.quantity()) {
                log.warn("[inventory] insufficient stock sku={} available={} requested={}",
                    item.sku(), stock.getAvailableQty(), item.quantity());
                return ResponseEntity.status(409).body(Map.of("message",
                    "Insufficient stock for " + item.sku() + " (available=" + stock.getAvailableQty() + ")"));
            }
        }

        // Deduct from available, add to reserved
        for (var item : req.items()) {
            StockEntity stock = stockRepository.findBySkuForUpdate(item.sku()).get();
            stock.setAvailableQty(stock.getAvailableQty() - item.quantity());
            stock.setReservedQty(stock.getReservedQty() + item.quantity());
            stockRepository.save(stock);
            log.info("[inventory] reserved sku={} qty={} available_remaining={}", item.sku(), item.quantity(), stock.getAvailableQty());
        }

        String reservationId = "res_" + UUID.randomUUID().toString().replace("-", "").substring(0, 8);

        String itemsJson;
        try {
            itemsJson = objectMapper.writeValueAsString(req.items());
        } catch (JsonProcessingException ex) {
            return ResponseEntity.status(500).body(Map.of("message", "Failed to serialize items"));
        }

        ReservationEntity reservation = new ReservationEntity();
        reservation.setReservationId(reservationId);
        reservation.setOrderId(req.orderId());
        reservation.setStatus("Reserved");
        reservation.setIdempotencyKey(idempotencyKey);
        reservation.setItemsJson(itemsJson);
        reservationRepository.save(reservation);

        log.info("[inventory] reservation created reservationId={} orderId={}", reservationId, req.orderId());

        return ResponseEntity.status(201).body(Map.of(
            "reservationId", reservationId,
            "orderId",       req.orderId(),
            "status",        "Reserved"
        ));
    }

    // ── POST /reservations/{id}/commit ─────────────────────────────────────

    @PostMapping("/reservations/{reservationId}/commit")
    @Transactional
    public ResponseEntity<?> commitReservation(
            @PathVariable String reservationId,
            @RequestHeader("Idempotency-Key") String idempotencyKey) {

        Optional<ReservationEntity> opt = reservationRepository.findByReservationId(reservationId);
        if (opt.isEmpty()) {
            log.warn("[inventory] commit not found reservationId={}", reservationId);
            return ResponseEntity.status(404).body(Map.of("message", "Reservation not found"));
        }
        ReservationEntity r = opt.get();
        if (!"Reserved".equals(r.getStatus())) {
            log.warn("[inventory] commit conflict reservationId={} status={}", reservationId, r.getStatus());
            return ResponseEntity.status(409).body(Map.of("message", "Reservation already " + r.getStatus()));
        }

        List<ReservationItem> items = deserializeItems(r.getItemsJson());
        for (var item : items) {
            stockRepository.findBySkuForUpdate(item.sku()).ifPresent(stock -> {
                stock.setReservedQty(stock.getReservedQty() - item.quantity());
                stockRepository.save(stock);
                log.info("[inventory] committed sku={} qty={} reserved_remaining={}", item.sku(), item.quantity(), stock.getReservedQty());
            });
        }

        r.setStatus("Committed");
        reservationRepository.save(r);
        log.info("[inventory] reservation committed reservationId={}", reservationId);

        return ResponseEntity.ok(Map.of("reservationId", reservationId, "status", "Committed"));
    }

    // ── POST /reservations/{id}/release ───────────────────────────────────

    @PostMapping("/reservations/{reservationId}/release")
    @Transactional
    public ResponseEntity<?> releaseReservation(
            @PathVariable String reservationId,
            @RequestHeader("Idempotency-Key") String idempotencyKey) {

        Optional<ReservationEntity> opt = reservationRepository.findByReservationId(reservationId);
        if (opt.isEmpty()) {
            log.warn("[inventory] release not found reservationId={}", reservationId);
            return ResponseEntity.status(404).body(Map.of("message", "Reservation not found"));
        }
        ReservationEntity r = opt.get();
        if (!"Reserved".equals(r.getStatus())) {
            log.warn("[inventory] release conflict reservationId={} status={}", reservationId, r.getStatus());
            return ResponseEntity.status(409).body(Map.of("message", "Reservation already " + r.getStatus()));
        }

        List<ReservationItem> items = deserializeItems(r.getItemsJson());
        for (var item : items) {
            stockRepository.findBySkuForUpdate(item.sku()).ifPresent(stock -> {
                stock.setAvailableQty(stock.getAvailableQty() + item.quantity());
                stock.setReservedQty(stock.getReservedQty() - item.quantity());
                stockRepository.save(stock);
                log.info("[inventory] released sku={} qty={} available_restored={}", item.sku(), item.quantity(), stock.getAvailableQty());
            });
        }

        r.setStatus("Released");
        reservationRepository.save(r);
        log.info("[inventory] reservation released reservationId={}", reservationId);

        return ResponseEntity.ok(Map.of("reservationId", reservationId, "status", "Released"));
    }

    // ── GET /stock/{sku} ───────────────────────────────────────────────────

    @GetMapping("/stock/{sku}")
    public ResponseEntity<?> getStock(@PathVariable String sku) {
        Optional<StockEntity> opt = stockRepository.findBySku(sku);
        if (opt.isEmpty()) {
            log.warn("[inventory] GET /stock/{} not found", sku);
            return ResponseEntity.status(404).body(Map.of("message", "SKU not found"));
        }
        StockEntity stock = opt.get();
        log.info("[inventory] GET /stock/{} available={} reserved={}", sku, stock.getAvailableQty(), stock.getReservedQty());
        return ResponseEntity.ok(Map.of(
            "sku",          sku,
            "availableQty", stock.getAvailableQty(),
            "reservedQty",  stock.getReservedQty()
        ));
    }

    // ── Helpers ────────────────────────────────────────────────────────────

    private List<ReservationItem> deserializeItems(String itemsJson) {
        try {
            return objectMapper.readValue(itemsJson, new TypeReference<List<ReservationItem>>() {});
        } catch (JsonProcessingException ex) {
            log.error("[inventory] failed to deserialize items JSON: {}", ex.getMessage());
            return List.of();
        }
    }
}
