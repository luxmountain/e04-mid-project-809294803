package com.example.customer;

import com.example.customer.entity.CustomerEntity;
import com.example.customer.repository.CustomerRepository;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Optional;

@RestController
public class CustomerController {

    private static final Logger log = LoggerFactory.getLogger(CustomerController.class);

    private final CustomerRepository customerRepository;

    public CustomerController(CustomerRepository customerRepository) {
        this.customerRepository = customerRepository;
    }

    @GetMapping("/customers/{customerId}")
    public ResponseEntity<?> getCustomer(@PathVariable String customerId) {
        Optional<CustomerEntity> found = customerRepository.findByCustomerId(customerId);

        if (found.isEmpty()) {
            log.warn("[customer] GET /customers/{} not found", customerId);
            return ResponseEntity.status(404).body(Map.of("message", "Customer not found"));
        }

        CustomerEntity c = found.get();
        log.info("[customer] GET /customers/{} name={}", customerId, c.getFullName());

        Map<String, Object> resp = new LinkedHashMap<>();
        resp.put("customerId", c.getCustomerId());
        resp.put("fullName",   c.getFullName());
        resp.put("email",      c.getEmail());

        Map<String, Object> addr = new LinkedHashMap<>();
        addr.put("line1", c.getAddressLine1());
        if (c.getAddressLine2() != null) addr.put("line2", c.getAddressLine2());
        addr.put("city",       c.getCity());
        if (c.getPostalCode() != null) addr.put("postalCode", c.getPostalCode());
        addr.put("country",    c.getCountry());
        resp.put("defaultAddress", addr);

        return ResponseEntity.ok(resp);
    }
}
