# build.sh exports the local toolchain. No registry base or external frontend.
FROM scratch
ADD rootfs.tar /
ENV PATH=/opt/prove-python/bin:/usr/local/go/bin:/usr/local/bin:/usr/bin:/bin
COPY wheels/ /opt/prove-wheels/
RUN set -eu; command -v sleep; \
    set -- /opt/prove-wheels/*.whl; \
    if [ -f "$1" ]; then \
        python3 -I -m venv /opt/prove-python; \
        /opt/prove-python/bin/python3 -I -m pip --isolated --disable-pip-version-check install \
            --no-cache-dir --no-index --no-deps --only-binary=:all: "$@"; \
        /opt/prove-python/bin/python3 -I -m pip --isolated --disable-pip-version-check check; \
    fi
COPY node_modules/ /node_modules/
RUN chmod -R a+rX /node_modules
COPY gomodcache/ /opt/prove-gomodcache/
RUN chmod -R a+rX /opt/prove-gomodcache
ENV GOMODCACHE=/opt/prove-gomodcache
COPY gopath/ /opt/prove-gopath/
RUN chmod -R a+rX /opt/prove-gopath
WORKDIR /src
USER 65532:65532
CMD ["sleep", "60"]
