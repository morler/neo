import unittest
from collections import Counter

from probe import measure, rows


class ProbeTest(unittest.TestCase):
    def test_visible_text_not_reasoning_or_whitespace(self):
        def stream():
            yield b": heartbeat\n"
            yield b"\n"
            yield b'data: {"choices":[{"delta":{"reasoning_content":"secret"}}]}\n'
            yield b"\n"
            yield b'data: {"choices":[{"delta":{"content":" "}}]}\n'
            yield b"\n"
            yield b'data: {"choices":[{"delta":{"content":"answer"}}]}\n'
            yield b"\n"
            yield b"data: [DONE]\n"
            yield b"\n"
        clock = iter([2.0, 5.0]).__next__
        self.assertEqual(measure(stream(), 0.0, clock), ("ok", 2.0, 5.0))

    def test_truncated_stream_is_not_success(self):
        self.assertEqual(measure([], 0.0, lambda: 1.0), ("truncated", None, 1.0))

    def test_schedule_is_balanced(self):
        self.assertEqual(Counter(task for task, _ in rows()),
                         {"short": 5, "review": 5, "long": 5})


if __name__ == "__main__":
    unittest.main()
