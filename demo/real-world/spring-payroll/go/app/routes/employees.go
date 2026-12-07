package routes

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// employee is payroll.Employee: a Long id the database gives, a name and a role, both nullable.
type employee struct {
	id         int64
	name, role *string
}

// store is the H2 table behind EmployeeRepository: ids from one sequence, starting with the two
// employees LoadDatabase saves at start-up.
type store struct {
	mu     sync.Mutex
	rows   map[int64]*employee
	nextID int64
}

func newStore() *store {
	s := &store{rows: map[int64]*employee{}, nextID: 1}
	for _, e := range [][2]string{{"Bilbo Baggins", "burglar"}, {"Frodo Baggins", "thief"}} {
		name, role := e[0], e[1]
		s.insert(&employee{name: &name, role: &role})
	}
	return s
}

func (s *store) insert(e *employee) *employee {
	e.id = s.nextID
	s.nextID++
	s.rows[e.id] = e
	return e
}

// save is CrudRepository.save: a new employee (no id) is inserted; one with an id is merged
// into the row with that id, and Hibernate refuses one whose row does not exist (a 500).
func (s *store) save(e *employee, hasID bool) (*employee, error) {
	if !hasID {
		return s.insert(e), nil
	}
	row, ok := s.rows[e.id]
	if !ok {
		return nil, errors.New("row was updated or deleted by another transaction")
	}
	row.name, row.role = e.name, e.role
	return row, nil
}

// GET /employees: every employee, in id order.
func (s *store) all(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	ids := make([]int64, 0, len(s.rows))
	for id := range s.rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	var b bytes.Buffer
	b.WriteByte('[')
	for i, id := range ids {
		if i > 0 {
			b.WriteByte(',')
		}
		s.rows[id].writeJSON(&b)
	}
	b.WriteByte(']')
	s.mu.Unlock()
	writeJSON(w, b.Bytes())
}

// POST /employees: save the body as a new employee.
func (s *store) newEmployee(w http.ResponseWriter, r *http.Request) {
	e, hasID, status := readEmployee(r)
	if status != 0 {
		writeError(w, r, status)
		return
	}
	s.mu.Lock()
	saved, err := s.save(e, hasID)
	var b bytes.Buffer
	if err == nil {
		saved.writeJSON(&b)
	}
	s.mu.Unlock()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError)
		return
	}
	writeJSON(w, b.Bytes())
}

// GET /employees/{id}: the employee, or EmployeeNotFoundAdvice's 404 with its message.
func (s *store) one(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	row, found := s.rows[id]
	var b bytes.Buffer
	if found {
		row.writeJSON(&b)
	}
	s.mu.Unlock()
	if !found {
		notFound(w, r, id)
		return
	}
	writeJSON(w, b.Bytes())
}

// PUT /employees/{id}: replace the name and role of the employee with that id, or save the
// body as a new employee when there is none. The body is read first, as Spring resolves the
// @RequestBody argument before the @PathVariable one.
func (s *store) replaceEmployee(w http.ResponseWriter, r *http.Request) {
	e, hasID, status := readEmployee(r)
	if status != 0 {
		writeError(w, r, status)
		return
	}
	id, ok := pathID(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	var saved *employee
	var err error
	if row, found := s.rows[id]; found {
		row.name, row.role = e.name, e.role
		saved = row
	} else {
		saved, err = s.save(e, hasID)
	}
	var b bytes.Buffer
	if err == nil {
		saved.writeJSON(&b)
	}
	s.mu.Unlock()
	if err != nil {
		writeError(w, r, http.StatusInternalServerError)
		return
	}
	writeJSON(w, b.Bytes())
}

// DELETE /employees/{id}: deleteById, which ignores an id that has no row; a void method, so
// 200 with no body.
func (s *store) deleteEmployee(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, r, http.StatusBadRequest)
		return
	}
	s.mu.Lock()
	delete(s.rows, id)
	s.mu.Unlock()
	w.WriteHeader(http.StatusOK)
}

// pathID reads {id} as Spring converts a String to a Long: Long.parseLong.
func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

// readEmployee reads the @RequestBody as Jackson does with Spring Boot's settings: a JSON
// object, unknown properties ignored, scalars taken as text for the String fields. It returns
// the status Spring answers when it cannot (400 unreadable, 415 not JSON, 500 a null body).
func readEmployee(r *http.Request) (e *employee, hasID bool, status int) {
	body, err := readAll(r)
	if err != nil {
		return nil, false, http.StatusBadRequest
	}
	if ct := r.Header.Get("Content-Type"); ct == "" {
		// No Content-Type is application/octet-stream to Spring, unless there is no body.
		if len(body) == 0 {
			return nil, false, http.StatusBadRequest
		}
		return nil, false, http.StatusUnsupportedMediaType
	} else if !isJSON(ct) {
		return nil, false, http.StatusUnsupportedMediaType
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, false, http.StatusBadRequest
	}
	if v == nil {
		// save(null) throws IllegalArgumentException.
		return nil, false, http.StatusInternalServerError
	}
	fields, ok := v.(map[string]any)
	if !ok {
		return nil, false, http.StatusBadRequest
	}
	e = &employee{}
	for key, value := range fields {
		switch key {
		case "name", "role":
			text, ok := asString(value)
			if !ok {
				return nil, false, http.StatusBadRequest
			}
			if key == "name" {
				e.name = text
			} else {
				e.role = text
			}
		case "id":
			if value == nil {
				continue
			}
			id, ok := asLong(value)
			if !ok {
				return nil, false, http.StatusBadRequest
			}
			e.id, hasID = id, true
		}
	}
	return e, hasID, 0
}

func readAll(r *http.Request) ([]byte, error) {
	var b bytes.Buffer
	_, err := b.ReadFrom(r.Body)
	return b.Bytes(), err
}

// isJSON says whether Spring's Jackson converter reads the content type: application/json or
// application/*+json.
func isJSON(ct string) bool {
	mt, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return false
	}
	return mt == "application/json" || strings.HasPrefix(mt, "application/") && strings.HasSuffix(mt, "+json")
}

// asString is Jackson's StringDeserializer: null stays null, a string, number or boolean becomes
// its text, an object or array is refused.
func asString(v any) (*string, bool) {
	var s string
	switch v := v.(type) {
	case nil:
		return nil, true
	case string:
		s = v
	case json.Number:
		s = v.String()
	case bool:
		s = strconv.FormatBool(v)
	default:
		return nil, false
	}
	return &s, true
}

// asLong is Jackson's Long deserializer: an integer in range, or a string holding one.
func asLong(v any) (int64, bool) {
	var text string
	switch v := v.(type) {
	case json.Number:
		text = v.String()
	case string:
		text = strings.TrimSpace(v)
	default:
		return 0, false
	}
	id, err := strconv.ParseInt(text, 10, 64)
	return id, err == nil
}

// writeJSON writes a 200 with the JSON Spring's Jackson converter writes: application/json,
// with no charset.
func writeJSON(w http.ResponseWriter, body []byte) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(body)
}

// writeJSON writes the employee as Jackson does, properties in getter order.
func (e *employee) writeJSON(b *bytes.Buffer) {
	fmt.Fprintf(b, `{"id":%d,"name":`, e.id)
	writeString(b, e.name)
	b.WriteString(`,"role":`)
	writeString(b, e.role)
	b.WriteByte('}')
}

// writeString quotes as Jackson does: only `"`, `\` and control characters are escaped; HTML
// characters and non-ASCII text are written as they are.
func writeString(b *bytes.Buffer, s *string) {
	if s == nil {
		b.WriteString("null")
		return
	}
	b.WriteByte('"')
	for _, c := range []byte(*s) {
		switch c {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			if c < 0x20 {
				fmt.Fprintf(b, `\u%04X`, c)
			} else {
				b.WriteByte(c)
			}
		}
	}
	b.WriteByte('"')
}

// notFound is EmployeeNotFoundAdvice: a 404 whose body is the exception's message, written by
// Spring's String converter in the first type the client accepts (text/plain by default).
func notFound(w http.ResponseWriter, r *http.Request, id int64) {
	ct := "text/plain;charset=UTF-8"
	if accept := strings.TrimSpace(strings.Split(r.Header.Get("Accept"), ",")[0]); accept != "" {
		if mt, _, err := mime.ParseMediaType(accept); err == nil && !strings.Contains(mt, "*") && mt != "text/plain" {
			ct = mt
		}
	}
	w.Header().Set("Content-Type", ct)
	w.WriteHeader(http.StatusNotFound)
	fmt.Fprintf(w, "Could not find employee %d", id)
}
