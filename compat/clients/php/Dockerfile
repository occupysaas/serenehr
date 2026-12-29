FROM docker.io/library/composer:2@sha256:e9b7acaf51666397cca0df2e570b7e1bf01a3bb8154737244025b6e215baaa0e AS packages
COPY composer.json composer.lock ./
RUN composer install --no-dev --no-interaction --no-progress --ignore-platform-reqs

FROM docker.io/library/php:8.5-cli-alpine@sha256:1b48ad5ea01c402dc18f76243b8ff161212da7f344c4ebedef710a7d07961a13
WORKDIR /check
COPY --from=packages /app/vendor vendor
COPY check.php ./
CMD ["php", "-d", "curl.cainfo=/site/ca.pem", "-d", "error_reporting=E_ALL & ~E_DEPRECATED", "check.php"]
