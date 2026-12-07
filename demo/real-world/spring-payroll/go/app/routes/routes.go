package routes

import "net/http"

// Register registers the routes of the Spring app ported to Go: EmployeeController's five
// mappings, on an in-memory store that answers as the jar's H2 database did (employees.go), and
// Spring Boot's own answers to every other request (errors.go).
func Register(mux *http.ServeMux) {
	s := newStore()
	mux.HandleFunc("GET /employees", s.all)
	mux.HandleFunc("POST /employees", s.newEmployee)
	mux.HandleFunc("GET /employees/{id}", s.one)
	mux.HandleFunc("PUT /employees/{id}", s.replaceEmployee)
	mux.HandleFunc("DELETE /employees/{id}", s.deleteEmployee)
	Unmatched = http.HandlerFunc(unmatched)
}
