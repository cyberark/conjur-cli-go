# Keycloak (Quarkus distribution) with curl and jq added for the CI helper scripts.
FROM registry.access.redhat.com/ubi9 AS ubi-micro-build
RUN mkdir -p /mnt/rootfs
RUN dnf install --installroot /mnt/rootfs jq curl --releasever 9 --setopt install_weak_deps=false --nodocs -y && \
    dnf --installroot /mnt/rootfs clean all && \
    rpm --root /mnt/rootfs -e --nodeps setup

FROM quay.io/keycloak/keycloak
COPY --from=ubi-micro-build /mnt/rootfs /
WORKDIR /opt/keycloak
RUN keytool -genkeypair -storepass password -storetype PKCS12 -keyalg RSA -keysize 2048 \
      -dname "CN=keycloak" -alias server -ext "SAN:c=DNS:keycloak,DNS:localhost" \
      -keystore conf/server.keystore
RUN /opt/keycloak/bin/kc.sh build
EXPOSE 8080 8443
# Hostname is derived from the request so that the issuer matches the URL used
# by each client (http://keycloak:8080 internally, https://keycloak:8443 for OIDC).
ENTRYPOINT ["/opt/keycloak/bin/kc.sh", "start", "--http-port=8080", "--https-port=8443", \
  "--https-key-store-file=/opt/keycloak/conf/server.keystore", "--https-key-store-password=password", \
  "--hostname-strict=false", "--http-enabled=true"]
