package com.example.payment.service;

import com.example.payment.dto.CreatePaymentRequest;
import com.example.payment.dto.PaymentResponse;
import com.example.payment.dto.RefundPaymentRequest;
import com.example.payment.entity.PaymentEntity;
import com.example.payment.entity.PaymentStatus;
import com.example.payment.exception.BadRequestException;
import com.example.payment.exception.ConflictException;
import com.example.payment.exception.ResourceNotFoundException;
import com.example.payment.repository.PaymentRepository;
import org.springframework.stereotype.Service;
import org.springframework.transaction.annotation.Transactional;

import java.util.Locale;
import java.util.Optional;
import java.util.UUID;

@Service
public class PaymentService {
    private final PaymentRepository paymentRepository;

    public PaymentService(PaymentRepository paymentRepository) {
        this.paymentRepository = paymentRepository;
    }

    public record PaymentCreateResult(PaymentResponse response, boolean isReplay) {}

    @Transactional
    public PaymentCreateResult createPayment(String idempotencyKey, CreatePaymentRequest request) {
        requireIdempotencyKey(idempotencyKey);

        Optional<PaymentEntity> existing = findByIdempotencyKey(idempotencyKey);
        if (existing.isPresent()) {
            return new PaymentCreateResult(toResponse(existing.get()), true);
        }

        PaymentEntity payment = new PaymentEntity();
        payment.setPaymentId("pay_" + UUID.randomUUID().toString().replace("-", ""));
        payment.setOrderId(request.orderId().trim());
        payment.setAmount(request.amount().amount());
        payment.setCurrency(request.amount().currency().trim().toUpperCase(Locale.ROOT));
        payment.setStatus(PaymentStatus.PENDING);
        payment.setIdempotencyKey(idempotencyKey);
        paymentRepository.save(payment);

        payment.setStatus(PaymentStatus.CAPTURED);
        payment.setGatewayRef("gw_" + UUID.randomUUID().toString().replace("-", ""));
        paymentRepository.save(payment);

        return new PaymentCreateResult(toResponse(payment), false);
    }

    @Transactional(readOnly = true)
    public PaymentResponse getPayment(String paymentId) {
        PaymentEntity payment = findByPaymentId(paymentId)
            .orElseThrow(() -> new ResourceNotFoundException("Payment not found"));
        return toResponse(payment);
    }

    @Transactional
    public PaymentResponse refundPayment(String paymentId, String idempotencyKey, RefundPaymentRequest request) {
        requireIdempotencyKey(idempotencyKey);

        PaymentEntity payment = findByPaymentId(paymentId)
            .orElseThrow(() -> new ResourceNotFoundException("Payment not found"));

        if (payment.getStatus() == PaymentStatus.REFUNDED) {
            return toResponse(payment);
        }

        if (payment.getStatus() != PaymentStatus.CAPTURED) {
            throw new ConflictException("Only CAPTURED payments can be refunded");
        }

        if (!payment.getOrderId().equals(request.orderId().trim())) {
            throw new ConflictException("Refund orderId does not match payment");
        }

        String requestCurrency = request.amount().currency().trim().toUpperCase(Locale.ROOT);
        if (!payment.getAmount().equals(request.amount().amount()) || !payment.getCurrency().equals(requestCurrency)) {
            throw new ConflictException("Refund amount does not match payment");
        }

        payment.setStatus(PaymentStatus.REFUNDED);
        payment.setRefundReason(request.reason().trim());
        paymentRepository.save(payment);

        return toResponse(payment);
    }

    private void requireIdempotencyKey(String idempotencyKey) {
        if (idempotencyKey == null || idempotencyKey.isBlank()) {
            throw new BadRequestException("Idempotency-Key header is required");
        }
    }

    private Optional<PaymentEntity> findByIdempotencyKey(String idempotencyKey) {
        return paymentRepository.findAllByIdempotencyKey(idempotencyKey).stream().findFirst();
    }

    private Optional<PaymentEntity> findByPaymentId(String paymentId) {
        return paymentRepository.findAllByPaymentId(paymentId).stream().findFirst();
    }

    private PaymentResponse toResponse(PaymentEntity payment) {
        return new PaymentResponse(
            payment.getPaymentId(),
            payment.getOrderId(),
            payment.getAmount(),
            payment.getCurrency(),
            payment.getStatus().name(),
            payment.getGatewayRef(),
            payment.getFailureReason(),
            payment.getRefundReason(),
            payment.getCreatedAt(),
            payment.getUpdatedAt()
        );
    }
}
