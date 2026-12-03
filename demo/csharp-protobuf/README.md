# csharp-protobuf: Google.Protobuf's size computations, ported to Go

The C# unit rust-anything proved its C# support on (`demo/real-world/csharp-protobuf-rs`), taken
through go-anything's loop from start to finish. The original is
`csharp/src/Google.Protobuf/CodedOutputStream.ComputeSize.cs` of protobuf v36.2 (BSD-3-Clause,
Copyright 2008 Google Inc.; `LICENSE` is protobuf's): the static methods that say how many bytes a
field takes on the wire.

## What is here

| | |
| --- | --- |
| `src/Google.Protobuf/CodedOutputStream.ComputeSize.cs`, `WireFormat.cs` | protobuf's files, unchanged |
| `src/Google.Protobuf/Support.cs` | What the unit needs from the rest of the library: three members copied from `WritingPrimitives.cs`, and stand-ins for `IMessage` and `ByteString` |
| `Google.Protobuf.csproj` | The project the files belong to |
| `inputs.jsonl` | The inputs given to `record --inputs` (2,528 calls, rust-anything's) |
| `go/protobuf-go/` | The port module: `port/port.go` is the port, the rest is generated or recorded |
| `cli/` | A caller, compiled with the original or with the port's wrapper (`Program.cs` is the same file) |
| `check.sh` | Builds everything and runs every check |

## How it was made

```sh
go-anything bridge . src/Google.Protobuf/CodedOutputStream.ComputeSize.cs --out go/protobuf-go --name protobuf-go
go-anything record go/protobuf-go --inputs inputs.jsonl --messages
# port/port.go written by hand; ComputeStringSize takes its argument as goany.Value
go-anything refresh go/protobuf-go
go-anything build go/protobuf-go && go-anything diff go/protobuf-go && go-anything gate go/protobuf-go
```

`bridge` ports the 16 methods rust-anything ported and keeps the same six in C#: the three that
take or return `ulong` (wider than a JSON-safe integer), and the ones taking `IMessage` or
`ByteString`.

## Result

`diff`: 2,995/2,995 recorded cases match (2,528 from `inputs.jsonl`, the rest generated), error
messages compared. `gate` passes every check. The unchanged caller prints the same 2,528 lines from
protobuf's C# and from the Go port, which .NET loads with `[DllImport]` from next to the app.

Two recorded strings hold a lone UTF-16 surrogate (`{"$utf16": [55296]}`). rust-anything lists
them in `known-diffs.jsonl`, because its port takes a Rust `String`; here `ComputeStringSize` takes
the raw `goany.Value` and counts the UTF-16 units itself, as `Encoding.UTF8.GetByteCount` does (a
lone surrogate is U+FFFD, three bytes), so no difference is accepted.
