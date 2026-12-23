import unittest
from compare import compare


class Comparison(unittest.TestCase):
    def test_mutations(self):
        tall, wide = "PASS hello/42 tall", "PASS hello/42 wide"
        baseline = [tall, wide, "pause", "resume", wide]
        probe = ["callback-ok", "resume", *baseline[:-1], tall, wide]
        compare(probe, baseline)
        for bad in (probe[:-1], probe[1:], probe + ["resume"] * 20,
                    probe + ["invalid"], probe + [tall]):
            with self.assertRaises(ValueError):
                compare(bad, baseline)
        with self.assertRaises(ValueError):
            compare(probe, baseline[:-1] + [tall])
