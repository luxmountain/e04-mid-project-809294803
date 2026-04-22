package com.example.billing.repository;

import com.example.billing.entity.InvoiceEntity;
import org.springframework.data.jpa.repository.JpaRepository;

import java.util.Optional;

public interface InvoiceRepository extends JpaRepository<InvoiceEntity, Long> {

    Optional<InvoiceEntity> findByInvoiceId(String invoiceId);

    Optional<InvoiceEntity> findByIdempotencyKey(String key);
}
