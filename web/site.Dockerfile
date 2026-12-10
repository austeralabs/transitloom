# transitloom.com, the public site and docs. Build from the repository root:
# docker build -f web/site.Dockerfile -t transitloom-site .
FROM node:24-alpine AS web
WORKDIR /app
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ .
RUN npm run build

FROM caddy:2-alpine
COPY web/site.Caddyfile /etc/caddy/Caddyfile
COPY --from=web /app/dist/ /srv/
