package codegen

// RubyStdout is the Ruby class the shadow keeps what a call prints with (rust-anything's
// `codegen_ruby::STDOUT_RB`): one proxy stands in for $stdout while any call is in flight, and
// sends what a thread writes to the buffers of the calls running on that thread, innermost
// first, then on to the real $stdout unless a buffer holds it back. Another thread's output, the
// app's, goes straight to the real $stdout, and the last call to finish puts the real one back.
// A second copy loaded while a call is in flight keeps the first (`unless defined?`), so the
// count of calls in flight is never reset.
const RubyStdout = `
unless defined?(GoAnythingStdout)
class GoAnythingStdout < StringIO
  LOCK = Mutex.new
  @users = 0
  @proxy = nil

  # Runs the block with what this thread prints written to buffer too; passes: whether it also
  # goes on to the real $stdout.
  def self.printed(buffer, passes)
    LOCK.synchronize do
      if @users.zero?
        @proxy = new($stdout)
        $stdout = @proxy
      end
      @users += 1
    end
    sinks = (Thread.current[:go_anything_sinks] ||= [])
    sinks.push([buffer, passes])
    begin
      yield
    ensure
      sinks.pop
      LOCK.synchronize do
        @users -= 1
        if @users.zero?
          $stdout = @proxy.real if $stdout.equal?(@proxy)
          @proxy = nil
        end
      end
    end
  end

  attr_reader :real

  def initialize(real)
    super()
    @real = real
  end

  def write(*parts)
    (Thread.current[:go_anything_sinks] || []).reverse_each do |buffer, passes|
      buffer.write(*parts)
      return parts.sum { |part| part.to_s.bytesize } unless passes
    end
    @real.write(*parts)
  end
end
end
`
