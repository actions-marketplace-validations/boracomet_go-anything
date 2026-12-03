module Textkit
  # Functions that change their arguments or print: go-anything's own, for the post-call state.
  module Effects
    module_function

    # @param s [String]
    # @return [Integer]
    def exclaim(s)
      s << "!"
      s.size
    end

    # @param xs [Array<Integer>]
    # @return [Integer]
    def sort_and_sum(xs)
      xs.sort!
      xs.sum
    end

    # @param text [String]
    # @return [String]
    def shout(text)
      puts text.upcase
      text.upcase
    end
  end
end
