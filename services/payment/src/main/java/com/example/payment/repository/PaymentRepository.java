package com.example.payment.repository;

import com.example.payment.entity.PaymentEntity;
import org.springframework.data.jpa.repository.JpaRepository;

import java.util.List;

public interface PaymentRepository extends JpaRepository<PaymentEntity, Long> {
    List<PaymentEntity> findAllByPaymentId(String paymentId);
    List<PaymentEntity> findAllByIdempotencyKey(String idempotencyKey);
}
