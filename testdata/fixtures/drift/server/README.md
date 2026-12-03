# divserve

A small HTTP server used to test `go-anything app drift`. It listens on `PORT` (default 8080).

```console
$ curl http://localhost:8080/hello
hello
$ curl http://localhost:8080/div/7/2
$ curl http://localhost:8080/div/1/0
$ curl http://localhost:8080/missing
```
