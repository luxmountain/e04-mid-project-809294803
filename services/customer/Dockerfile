FROM maven:3.9.8-eclipse-temurin-21 AS build
WORKDIR /app
COPY pom.xml ./
COPY src ./src
RUN mvn -q -DskipTests package

FROM curlimages/curl:8.6.0 AS agent
RUN curl -fsSL --retry 5 --retry-all-errors --retry-delay 2 \
    https://repo1.maven.org/maven2/io/opentelemetry/javaagent/opentelemetry-javaagent/2.3.0/opentelemetry-javaagent-2.3.0.jar \
    -o /tmp/otel-agent.jar

FROM eclipse-temurin:21-jre
WORKDIR /app
COPY --from=agent /tmp/otel-agent.jar /app/otel-agent.jar
COPY --from=build /app/target/*.jar app.jar
EXPOSE 5000
ENTRYPOINT ["java", "-jar", "/app/app.jar"]
