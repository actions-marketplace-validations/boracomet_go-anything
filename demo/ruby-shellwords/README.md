# Ruby: Shellwords

`shellwords.rb` is Ruby's own standard-library module (Shellwords 0.2.2, the copy Ruby 4.0.7
ships), unchanged: splitting a line the way the Bourne shell does (`shellsplit`), escaping a word
for it (`shellescape`) and joining words (`shelljoin`). rust-anything proved its Ruby support on
the same module (Ruby 3.3's copy). Ruby's library is under the Ruby license or the 2-clause BSD
license.

- `exports.json` types the three parameters as Strings (`bridge --exports`): `shellescape` calls
  `to_s` on any value, and the callers this port is for pass Strings.
- `inputs.jsonl` are shell lines a caller passes, on top of what `record` generates.
- `go/shellwords-go/port/port.go` is the port, by hand: the scan of `shellsplit`'s regex written
  as a loop, with its error messages.
- `check.sh` builds the port and runs `diff`, `gate`, and `cli.rb` (a caller, unchanged) once on
  the original and once on the port (`run_switched.rb` loads the port's wrapper after the
  original), and requires the same bytes from both.
