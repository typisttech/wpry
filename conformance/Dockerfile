# check=skip=InvalidDefaultArgInFrom
ARG WORDPRESS_IMAGE
FROM ${WORDPRESS_IMAGE}

RUN ln -s /usr/src/wordpress /wordpress
WORKDIR /
ENTRYPOINT []
CMD ["php", "--version"]
