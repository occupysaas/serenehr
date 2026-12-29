FROM docker.io/library/composer:2@sha256:e9b7acaf51666397cca0df2e570b7e1bf01a3bb8154737244025b6e215baaa0e AS packages
COPY composer.json composer.lock ./
RUN composer install --no-dev --no-interaction --no-progress --ignore-platform-reqs

FROM docker.io/library/php:8.6-cli-alpine@sha256:f8de47c5fe9444c5f58d92e16955465c31a6fe7667e0324eaf6d72ac8e54905a
WORKDIR /check
COPY --from=packages /app/vendor vendor
COPY check.php ./
CMD ["php", "-d", "curl.cainfo=/site/ca.pem", "-d", "error_reporting=E_ALL & ~E_DEPRECATED", "check.php"]
