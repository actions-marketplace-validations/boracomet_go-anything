"""A CLI that adds a user to app.db. ROWS=0 is the port that forgets the row."""
import os
import sqlite3
import sys

name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
db = sqlite3.connect("app.db")
db.execute("create table if not exists users(id integer primary key, name text)")
for _ in range(int(os.environ.get("ROWS", "1"))):
    db.execute("insert into users(name) values (?)", (name,))
db.commit()
print("added", name)
