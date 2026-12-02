import unittest

from durations import format_duration, parse_duration


class ParseDuration(unittest.TestCase):
    def test_parts(self):
        self.assertEqual(parse_duration("1h30m"), 5400)
        self.assertEqual(parse_duration("90s"), 90)
        self.assertEqual(parse_duration(" 2h "), 7200)
        self.assertEqual(parse_duration("1h1m1s"), 3661)

    def test_bad(self):
        for text in ("", "1x", "h1", "1h 30m"):
            with self.assertRaises(ValueError):
                parse_duration(text)


class FormatDuration(unittest.TestCase):
    def test_round_trip(self):
        for text in ("1h30m", "90s", "2h"):
            self.assertEqual(parse_duration(format_duration(parse_duration(text))), parse_duration(text))

    def test_short(self):
        self.assertEqual(format_duration(5400, short=True), "1:30:00")
        self.assertEqual(format_duration(0), "0s")


if __name__ == "__main__":
    unittest.main()
