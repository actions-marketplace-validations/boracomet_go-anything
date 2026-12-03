# A caller of Shellwords: reads one call per line ({"fn": name, "args": [..]}) and prints what it
# answered, or the class and message of what it raised. It does not change when the port is on.
require "json"
require_relative "shellwords"

$stdin.each_line do |line|
  call = JSON.parse(line)
  begin
    puts JSON.generate(Shellwords.public_send(call["fn"], *call["args"]))
  rescue ArgumentError => e
    puts "#{e.class}: #{e.message}"
  end
end
