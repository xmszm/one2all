import unittest
from package import next_version


class ReleaseNumber(unittest.TestCase):
    def test_carry(self):
        for current, expected in [('0.8.5', '0.8.6'), ('0.8.9', '0.8.10'),
                                  ('0.8.99', '0.9.0'), ('0.99.99', '1.0.0')]:
            self.assertEqual(next_version(current), expected)

    def test_noncanonical(self):
        for invalid in ['0.8.100', '1.100.0', '0.08.01', '0.8', '1.0.x']:
            with self.assertRaises(ValueError):
                next_version(invalid)


if __name__ == '__main__':
    unittest.main()
