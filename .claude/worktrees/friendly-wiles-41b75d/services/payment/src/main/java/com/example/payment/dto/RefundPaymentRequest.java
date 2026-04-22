package com.example.payment.dto;

import jakarta.validation.Valid;
import jakarta.validation.constraints.NotBlank;
import jakarta.validation.constraints.NotNull;

public record RefundPaymentRequest(
    @NotBlank String orderId,
    @NotNull @Valid Money amount,
    @NotBlank String reason
) {
}
