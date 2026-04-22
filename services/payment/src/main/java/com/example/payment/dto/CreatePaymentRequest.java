package com.example.payment.dto;

import jakarta.validation.constraints.NotNull;
import jakarta.validation.constraints.NotBlank;

public record CreatePaymentRequest(
    @NotBlank String orderId,
    @NotBlank String customerId,
    @NotNull Money amount
) {}
