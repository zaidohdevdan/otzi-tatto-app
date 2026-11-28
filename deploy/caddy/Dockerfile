# syntax=docker/dockerfile:1

FROM node:22-alpine AS web-builder
WORKDIR /web

COPY web/package.json web/package-lock.json ./
RUN npm ci

COPY web/ ./

ARG VITE_API_URL=""
ARG VITE_SUPPORT_WHATSAPP_URL=""
ARG VITE_SUPPORT_EMAIL=""
ENV VITE_API_URL=$VITE_API_URL
ENV VITE_SUPPORT_WHATSAPP_URL=$VITE_SUPPORT_WHATSAPP_URL
ENV VITE_SUPPORT_EMAIL=$VITE_SUPPORT_EMAIL

RUN npm run build

FROM caddy:2-alpine

COPY deploy/caddy/Caddyfile /etc/caddy/Caddyfile
COPY --from=web-builder /web/dist /srv

EXPOSE 80 443 443/udp
