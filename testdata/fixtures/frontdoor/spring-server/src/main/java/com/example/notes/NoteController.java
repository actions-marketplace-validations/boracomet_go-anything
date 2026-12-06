package com.example.notes;

import java.util.List;
import java.util.Map;

import org.springframework.http.ResponseEntity;
import org.springframework.web.bind.annotation.*;

@RestController
public class NoteController {
    record Note(long id, String title) {}

    static final List<Note> NOTES = List.of(new Note(1, "first"), new Note(2, "second"));

    @GetMapping("/health")
    public String health() {
        return "ok";
    }

    @GetMapping("/api/notes")
    public List<Note> index() {
        return NOTES;
    }

    @GetMapping("/api/notes/{id}")
    public ResponseEntity<Note> show(@PathVariable long id) {
        return NOTES.stream().filter(n -> n.id() == id).findFirst()
            .map(ResponseEntity::ok).orElse(ResponseEntity.notFound().build());
    }

    @PostMapping("/api/notes")
    public ResponseEntity<Note> store(@RequestBody Map<String, String> body) {
        return ResponseEntity.status(201).body(new Note(3, body.get("title")));
    }
}
