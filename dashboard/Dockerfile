# Build the React dashboard (Vite)
FROM node:20-alpine AS build

WORKDIR /app

COPY package.json package-lock.json* ./
# The lockfile is written by npm 11; node:20 ships npm 10, which rejects it as out of sync.
RUN npm install -g npm@11 && npm ci

COPY index.html vite.config.js ./
COPY public ./public
COPY src ./src

# Empty = same-origin requests via nginx proxy (see src/config.js: ?? not ||,
# so this deliberately-empty value isn't overridden by its localhost fallback)
ARG VITE_API_URL=
ENV VITE_API_URL=$VITE_API_URL

RUN npm run build

# Serve with nginx + API proxy
FROM nginx:1.27-alpine

COPY nginx.conf /etc/nginx/conf.d/default.conf
COPY --from=build /app/build /usr/share/nginx/html

EXPOSE 80

CMD ["nginx", "-g", "daemon off;"]
