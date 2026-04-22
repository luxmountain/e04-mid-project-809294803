package com.example.inventory;

import com.example.inventory.entity.StockEntity;
import com.example.inventory.repository.StockRepository;
import org.slf4j.Logger;
import org.slf4j.LoggerFactory;
import org.springframework.boot.CommandLineRunner;
import org.springframework.stereotype.Component;

@Component
public class DataSeeder implements CommandLineRunner {

    private static final Logger log = LoggerFactory.getLogger(DataSeeder.class);

    private final StockRepository stockRepository;

    public DataSeeder(StockRepository stockRepository) {
        this.stockRepository = stockRepository;
    }

    @Override
    public void run(String... args) {
        if (stockRepository.count() == 0) {
            stockRepository.save(new StockEntity("sku_iphone_15", 100, 0));
            stockRepository.save(new StockEntity("sku_macbook_pro", 50, 0));
            stockRepository.save(new StockEntity("sku_airpods", 200, 0));
            stockRepository.save(new StockEntity("sku_ipad_pro", 75, 0));
            log.info("[inventory] stock seeded with 4 SKUs");
        } else {
            log.info("[inventory] stock table already populated, skipping seed");
        }
    }
}
