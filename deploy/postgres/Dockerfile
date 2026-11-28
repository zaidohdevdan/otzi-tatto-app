FROM postgres:16-alpine

RUN apk add --no-cache openssl

COPY entrypoint-tls.sh /usr/local/bin/entrypoint-tls.sh
RUN chmod +x /usr/local/bin/entrypoint-tls.sh

ENTRYPOINT ["/usr/local/bin/entrypoint-tls.sh"]
CMD ["postgres"]
