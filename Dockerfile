FROM alpine

ARG ARCH

RUN sed -i 's/dl-cdn.alpinelinux.org/mirrors.tuna.tsinghua.edu.cn/g' /etc/apk/repositories && \
	apk update --no-cache && apk --no-cache add curl bash sqlite

ENV TZ=Asia/Shanghai

WORKDIR /app
COPY ./frp-panel-${ARCH} /app/frp-panel
COPY ./etc /app/etc

RUN ln -sf /app/etc/Shanghai /etc/localtime && mv /app/etc/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt && mkdir -p /data

# web port
EXPOSE 9881

# rpc port
EXPOSE 9882

ENV DB_DSN=/data/frpp-v02/master.db?_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)

ENTRYPOINT [ "/app/frp-panel" ]

CMD [ "master" ]