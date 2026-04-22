package com.example.inventory.repository;

import com.example.inventory.entity.ReservationEntity;
import org.springframework.data.jpa.repository.JpaRepository;

import java.util.Optional;

public interface ReservationRepository extends JpaRepository<ReservationEntity, Long> {

    Optional<ReservationEntity> findByReservationId(String reservationId);

    Optional<ReservationEntity> findByIdempotencyKey(String key);
}
