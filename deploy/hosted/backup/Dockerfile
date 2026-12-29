# Use the database's major version or a newer one.
FROM postgres:18-alpine

RUN apk add --no-cache age curl openssl \
    && install -d -o postgres -g postgres /work

COPY --chmod=755 backup.sh restore.sh /usr/local/bin/

USER postgres
WORKDIR /work
ENTRYPOINT []
CMD ["backup.sh"]
