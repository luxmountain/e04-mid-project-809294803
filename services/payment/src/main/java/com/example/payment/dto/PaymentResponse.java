package com.example.payment.dto;

import java.time.Instant;

public record PaymentResponse(
    String paymentId,
    String orderId,
    Long amount,
    String currency,
    String status,
    String gatewayRef,
    String failureReason,
    String refundReason,
    Instant createdAt,
    Instant updatedAt
) {}
