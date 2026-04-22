package com.example.billing;

import com.example.billing.entity.InvoiceEntity;
import com.example.billing.repository.InvoiceRepository;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

import java.util.Map;
import java.util.Optional;
import java.util.UUID;

@RestController
public class InvoiceController {

    private static final Logger log = LoggerFactory.getLogger(InvoiceController.class);

    // ── Models ─────────────────────────────────────────────────────────────

    record Money(long amount, String currency) {}

    record CreateInvoiceRequest(String orderId, String customerId, Money total) {}

    // ── Repository ─────────────────────────────────────────────────────────

    private final InvoiceRepository invoiceRepository;

    public InvoiceController(InvoiceRepository invoiceRepository) {
        this.invoiceRepository = invoiceRepository;
    }

    // ── POST /invoices ─────────────────────────────────────────────────────

    @PostMapping("/invoices")
    public ResponseEntity<?> createInvoice(
            @RequestHeader("Idempotency-Key") String idempotencyKey,
            @RequestBody CreateInvoiceRequest req) {

        if (req.orderId() == null || req.customerId() == null || req.total() == null) {
            return ResponseEntity.badRequest().body(Map.of("message", "orderId, customerId, and total are required"));
        }

        Optional<InvoiceEntity> existing = invoiceRepository.findByIdempotencyKey(idempotencyKey);
        if (existing.isPresent()) {
            InvoiceEntity inv = existing.get();
            log.info("[billing] duplicate idempotency-key={} invoiceId={}", idempotencyKey, inv.getInvoiceId());
            return ResponseEntity.status(201).body(invoiceToMap(inv));
        }

        log.info("[billing] POST /invoices orderId={} customerId={} amount={} {}",
            req.orderId(), req.customerId(), req.total().amount(), req.total().currency());

        String invoiceId = "inv_" + UUID.randomUUID().toString().replace("-", "").substring(0, 8);

        InvoiceEntity entity = new InvoiceEntity();
        entity.setInvoiceId(invoiceId);
        entity.setOrderId(req.orderId());
        entity.setCustomerId(req.customerId());
        entity.setTotalAmount(req.total().amount());
        entity.setCurrency(req.total().currency());
        entity.setIdempotencyKey(idempotencyKey);

        InvoiceEntity saved = invoiceRepository.save(entity);

        log.info("[billing] invoice created invoiceId={} orderId={} amount={} {}",
            invoiceId, req.orderId(), req.total().amount(), req.total().currency());

        return ResponseEntity.status(201).body(invoiceToMap(saved));
    }

    // ── GET /invoices/{invoiceId} ──────────────────────────────────────────

    @GetMapping("/invoices/{invoiceId}")
    public ResponseEntity<?> getInvoice(@PathVariable String invoiceId) {
        Optional<InvoiceEntity> result = invoiceRepository.findByInvoiceId(invoiceId);
        if (result.isEmpty()) {
            log.warn("[billing] GET /invoices/{} not found", invoiceId);
            return ResponseEntity.status(404).body(Map.of("message", "Invoice not found"));
        }
        log.info("[billing] GET /invoices/{}", invoiceId);
        return ResponseEntity.ok(invoiceToMap(result.get()));
    }

    // ── Helper ─────────────────────────────────────────────────────────────

    private Map<String, Object> invoiceToMap(InvoiceEntity inv) {
        return Map.of(
            "invoiceId",  inv.getInvoiceId(),
            "orderId",    inv.getOrderId(),
            "customerId", inv.getCustomerId(),
            "total",      Map.of("amount", inv.getTotalAmount(), "currency", inv.getCurrency())
        );
    }
}
