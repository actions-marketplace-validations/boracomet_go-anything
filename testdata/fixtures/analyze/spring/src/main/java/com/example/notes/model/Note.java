package com.example.notes.model;

import jakarta.persistence.Entity;
import jakarta.persistence.GeneratedValue;
import jakarta.persistence.Id;
import jakarta.validation.constraints.NotBlank;

@Entity
public class Note {
    @Id
    @GeneratedValue
    public Long id;

    @NotBlank
    public String title;

    public String body;
}
