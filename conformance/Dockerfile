# check=skip=InvalidDefaultArgInFrom
ARG WORDPRESS_IMAGE
# WP-CLI 3.0.1. Keep PHP and WordPress from the reference image.
FROM wordpress:cli@sha256:50ab25a2d8495c847057edad73787e26b8246c984d238090efe0cc001e93897c AS cli
FROM ${WORDPRESS_IMAGE}
COPY --from=cli /usr/local/bin/wp /usr/local/bin/wp

RUN ln -s /usr/src/wordpress /wordpress
WORKDIR /wordpress
USER www-data
ENTRYPOINT []
CMD ["php", "--version"]
