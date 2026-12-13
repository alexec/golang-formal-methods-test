import unittest
from pilot_budget import MODEL, Usage, USD, MAX_COMPUTE, MAX_MODEL


class Meter(unittest.TestCase):
    def test_accounting(self):
        event = dict(model=MODEL, service_tier="default", usage=dict(input_tokens=8000,
                     input_tokens_details=dict(cached_tokens=2000), output_tokens=1000, total_tokens=9000))
        usage = Usage().record(event).record(event)
        self.assertEqual(usage.tokens, 18000)
        self.assertEqual(usage.cost, 18_300_000)
        event["usage"]["total_tokens"] = 9001
        with self.assertRaises(ValueError):
            usage.record(event)

    def test_caps(self):
        self.assertEqual(MAX_MODEL, 450_000_000)
        self.assertEqual(MAX_COMPUTE, 550_000_000)
        u = Usage(50000, 0, 10000)
        self.assertTrue(u.admit(30000, 10000, MAX_COMPUTE, 23*USD))
        self.assertFalse(u.admit(30000, 10001, 0, 0))
        self.assertFalse(u.admit(1, 1, None, 0))
        self.assertFalse(u.admit(1, 1, MAX_COMPUTE+1, 0))
        self.assertFalse(u.admit(1, 1, 0, 24*USD))

    def test_missing_usage(self):
        with self.assertRaises(KeyError):
            Usage().record({})
        with self.assertRaises(ValueError):
            Usage(10, 11, 0)
