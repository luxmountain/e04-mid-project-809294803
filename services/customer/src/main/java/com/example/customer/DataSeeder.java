package com.example.customer;

import com.example.customer.entity.CustomerEntity;
import com.example.customer.repository.CustomerRepository;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.boot.CommandLineRunner;
import org.springframework.stereotype.Component;

@Component
public class DataSeeder implements CommandLineRunner {

    private static final Logger log = LoggerFactory.getLogger(DataSeeder.class);

    private final CustomerRepository repository;

    public DataSeeder(CustomerRepository repository) {
        this.repository = repository;
    }

    @Override
    public void run(String... args) {
        if (repository.count() == 0) {
            CustomerEntity c1 = new CustomerEntity();
            c1.setCustomerId("cus_456");
            c1.setFullName("Nguyen Van A");
            c1.setEmail("customer@example.com");
            c1.setAddressLine1("1 Vo Van Ngan");
            c1.setAddressLine2("Thu Duc Campus");
            c1.setCity("Ho Chi Minh City");
            c1.setPostalCode("700000");
            c1.setCountry("VN");

            CustomerEntity c2 = new CustomerEntity();
            c2.setCustomerId("cus_001");
            c2.setFullName("Tran Thi B");
            c2.setEmail("tran.b@example.com");
            c2.setAddressLine1("10 Nguyen Hue");
            c2.setAddressLine2(null);
            c2.setCity("Ho Chi Minh City");
            c2.setPostalCode("700000");
            c2.setCountry("VN");

            CustomerEntity c3 = new CustomerEntity();
            c3.setCustomerId("cus_002");
            c3.setFullName("Le Van C");
            c3.setEmail("le.c@example.com");
            c3.setAddressLine1("5 Hang Bai");
            c3.setAddressLine2(null);
            c3.setCity("Ha Noi");
            c3.setPostalCode("100000");
            c3.setCountry("VN");

            repository.save(c1);
            repository.save(c2);
            repository.save(c3);

            log.info("[customer] seeded 3 customers");
        }
    }
}
