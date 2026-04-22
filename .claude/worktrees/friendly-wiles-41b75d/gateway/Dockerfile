FROM kong:3.7

# Run Kong in DB-less mode with declarative config.
ENV KONG_DATABASE=off
ENV KONG_DECLARATIVE_CONFIG=/etc/kong/kong.yml
ENV KONG_PROXY_LISTEN=0.0.0.0:8000
ENV KONG_ADMIN_LISTEN=0.0.0.0:8001
ENV KONG_LOG_LEVEL=info

COPY kong.yml /etc/kong/kong.yml

EXPOSE 8000 8001
