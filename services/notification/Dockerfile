FROM python:3.12-slim

WORKDIR /app

ENV PYTHONDONTWRITEBYTECODE=1
ENV PYTHONUNBUFFERED=1
ENV PIP_DEFAULT_TIMEOUT=180
ENV PIP_RETRIES=12

COPY requirements.txt ./
RUN pip install --no-cache-dir --timeout 180 --retries 12 "setuptools<81" && \
    pip install --no-cache-dir --timeout 180 --retries 12 -r requirements.txt && \
    opentelemetry-bootstrap -a install

COPY src ./src

EXPOSE 5000

CMD ["opentelemetry-instrument", "uvicorn", "src.app:app", "--host", "0.0.0.0", "--port", "5000"]
