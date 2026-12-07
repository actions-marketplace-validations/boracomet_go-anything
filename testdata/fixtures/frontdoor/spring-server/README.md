# spring-server

A Spring Boot 3 app's source (`pom.xml`, `src/main/java`) and, in `standin/Original.java`, the
server the tests run in its place: a single Java file on the JDK's own `com.sun.net.httpserver`
that answers what the controllers answer. It is not Spring. The tests run it with `java` alone
(no Maven, no download) so that `app front-door --spring` can be recorded, built, replayed,
ported and lifted on any machine with a JDK; the Spring source is what `obligations` and the
front door's route list read.
