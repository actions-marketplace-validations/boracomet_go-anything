package com.example.notes.web;

import java.util.List;

import jakarta.validation.Valid;
import org.springframework.beans.factory.annotation.Value;
import org.springframework.http.HttpStatus;
import org.springframework.web.bind.annotation.*;

import com.example.notes.model.Note;
import com.example.notes.repo.NoteRepository;

@RestController
@RequestMapping("/api/notes")
public class NoteController {
    private final NoteRepository notes;

    @Value("${notes.page-size:20}")
    private int pageSize;

    public NoteController(NoteRepository notes) {
        this.notes = notes;
    }

    @GetMapping
    public List<Note> index() {
        return notes.findAll();
    }

    @GetMapping("/{id}")
    public Note show(@PathVariable Long id) {
        return notes.findById(id).orElseThrow();
    }

    @PostMapping
    @ResponseStatus(HttpStatus.CREATED)
    public Note store(@Valid @RequestBody Note note) {
        return notes.save(note);
    }

    @DeleteMapping("/{id}")
    @ResponseStatus(HttpStatus.NO_CONTENT)
    public void destroy(@PathVariable Long id) {
        notes.deleteById(id);
    }
}
