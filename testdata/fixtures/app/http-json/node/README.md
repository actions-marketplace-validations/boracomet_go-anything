# items

A small JSON server for `go-anything app record --http` and `app replay`. It listens on `PORT`
(default 8080).

```console
$ curl http://localhost:8080/items
$ curl http://localhost:8080/items/1
$ curl http://localhost:8080/items/9
$ curl -X POST -H 'Content-Type: application/json' -d '{"name":"plum","price":4}' http://localhost:8080/items
$ curl http://localhost:8080/time
```
