"""Pilot model accounting. No network calls. Prices in nano-USD per token."""
from dataclasses import dataclass

# https://developers.openai.com/api/docs/models/gpt-5.4-mini
MODEL = "gpt-5.4-mini-2026-03-17"
EFFORT = "medium"
LIMIT = 100_000
USD = 1_000_000_000
RATES = (750, 75, 4500)
BUDGET = 25 * USD
MAX_MODEL = LIMIT * max(RATES)
MAX_COMPUTE = USD - MAX_MODEL
RESERVE = BUDGET - 24 * USD


@dataclass(frozen=True)
class Usage:
    inputs: int = 0
    cached: int = 0
    outputs: int = 0

    def __post_init__(self):
        if not all(type(x) is int and x >= 0 for x in (self.inputs, self.cached, self.outputs)):
            raise ValueError("Missing or invalid token counts")
        if self.cached > self.inputs:
            raise ValueError("Cached input is a subset of input")

    @property
    def tokens(self):
        return self.inputs + self.outputs

    @property
    def cost(self):
        return sum(n * rate for n, rate in zip(
            (self.inputs - self.cached, self.cached, self.outputs), RATES))

    def record(self, response):
        usage = response["usage"]
        if response["model"] != MODEL or response.get("service_tier") != "default":
            raise ValueError("Unexpected model or pricing tier")
        delta = Usage(usage["input_tokens"], usage["input_tokens_details"]["cached_tokens"],
                      usage["output_tokens"])
        if delta.tokens != usage["total_tokens"]:
            raise ValueError("Usage totals do not reconcile")
        # Preserve actual charges even if a response exceeds the expected limits.
        return Usage(self.inputs + delta.inputs, self.cached + delta.cached, self.outputs + delta.outputs)

    def admit(self, input_bound, output_bound, compute_bound, already_committed):
        """Before dispatch. Bounds include all context and full job compute.
        already_committed includes all other jobs' charges and outstanding reservations.
        Caller must serialize reservations, forbid retries and enforce the time limit.
        """
        numbers = (input_bound, output_bound, compute_bound, already_committed)
        if not all(type(x) is int and x >= 0 for x in numbers):
            return False
        if not input_bound or not output_bound or compute_bound > MAX_COMPUTE:
            return False
        return (self.tokens + input_bound + output_bound <= LIMIT
                and already_committed + USD <= BUDGET - RESERVE)
