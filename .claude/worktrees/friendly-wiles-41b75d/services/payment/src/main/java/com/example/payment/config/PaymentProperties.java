package com.example.payment.config;

import org.springframework.boot.context.properties.ConfigurationProperties;

@ConfigurationProperties(prefix = "payment")
public class PaymentProperties {
    private long approvalThreshold;

    public long getApprovalThreshold() { return approvalThreshold; }
    public void setApprovalThreshold(long approvalThreshold) { this.approvalThreshold = approvalThreshold; }
}
