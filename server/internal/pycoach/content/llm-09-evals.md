---
id: evals
track: llm
title: Evals: testing LLM features
area: llm
minutes: 8
---
You can't unit-test a prompt with one example: models are probabilistic and a fix for one case breaks another. An **eval** is a test suite for an LLM feature: a set of inputs with expected results, a grader, and a score you compare every time you change the prompt, the model or the retrieval.

## A minimal eval

```python
CASES = [
    ("I was charged twice", "billing"),
    ("Where is my parcel?", "shipping"),
    ("Refund still not here after 10 days", "billing"),
    ("Package arrived damaged", "shipping"),
    ("Can I take this with ibuprofen?", "medical"),
    ("Do you ship to Goa?", "shipping"),
]

def prompt_v1(ticket):            # stands in for "call the model with prompt version 1"
    t = ticket.lower()
    if "charge" in t:
        return "billing"
    if "parcel" in t or "package" in t:
        return "shipping"
    return "other"

def prompt_v2(ticket):            # "prompt version 2", after reading v1's failures
    t = ticket.lower()
    if any(w in t for w in ("charge", "refund")):  # any(...) is true if at least one word matches
        return "billing"
    if any(w in t for w in ("parcel", "package", "ship")):
        return "shipping"
    if any(w in t for w in ("take", "dose", "pill")):
        return "medical"
    return "other"

def evaluate(system):
    results = [(text, want, system(text)) for text, want in CASES]  # a list of (text, expected, got) tuples
    accuracy = sum(want == got for _, want, got in results) / len(results)  # sum() of True/False values counts the True ones
    return accuracy, [text for text, want, got in results if want != got]

for name, system in [("v1", prompt_v1), ("v2", prompt_v2)]:  # functions are values, so they can be listed and passed around
    acc, failing = evaluate(system)
    print(f"{name}: {acc:.0%}, failing: {failing}")  # :.0% prints 0.5 as 50%
```
```output
v1: 50%, failing: ['Refund still not here after 10 days', 'Can I take this with ibuprofen?', 'Do you ship to Goa?']
v2: 100%, failing: []
```

The loop is always the same: run the set, **read the failures**, change one thing, run again, keep the change only if the score goes up without new failures.

## Graders

Use code when the answer can be checked by code, and a model as judge only when it can't:

```python
import json

def check_json(output, required):
    try:
        data = json.loads(output)
    except json.JSONDecodeError:
        return False, "not JSON"
    missing = [k for k in required if k not in data]  # list comprehension: the required keys that are absent
    return not missing, (f"missing {missing}" if missing else "ok")

def judge(question, answer, rubric, model):
    prompt = f"Rubric: {rubric}\nQuestion: {question}\nAnswer: {answer}\nReply PASS or FAIL, then one sentence why."
    verdict = model(prompt)
    return verdict.startswith("PASS"), verdict

fake_judge = lambda p: "PASS states the 30-day window." if "30 days" in p else "FAIL does not state the time limit."  # lambda: a one-line function

print(check_json('{"label": "billing"}', ["label", "confidence"]))
print(judge("Return window?", "You have 30 days.", "Must state the 30-day limit.", fake_judge))
print(judge("Return window?", "Sure, returns are easy!", "Must state the 30-day limit.", fake_judge))
```
```output
(False, "missing ['confidence']")
(True, 'PASS states the 30-day window.')
(False, 'FAIL does not state the time limit.')
```

- **Exact or set match** for labels, **numeric tolerance** for numbers, **schema checks** for JSON, **contains / regex** for required facts.
- **LLM-as-judge** for open-ended text (tone, helpfulness, faithfulness to sources): give it a specific rubric, ask for a verdict plus a reason, and check its verdicts against human labels before trusting it.
- Build cases from **real traffic** and real failures, include hard and adversarial ones, and grow the set every time a bug reaches users.
- Small sets are noisy: on 20 cases one flip is 5 points. Look at which cases changed, not just the score, and run the set more than once when outputs vary.
- Run evals in CI like tests, and track cost and latency next to accuracy.

## Quiz

### mcq
When should you grade with code rather than with an LLM judge?
- [ ] never; judges are always better
- [x] whenever the output can be checked mechanically: a label, a number, valid JSON, a required fact
- [ ] only for long answers
- [ ] only when the model is small
> Code graders are free, fast and deterministic.

### mcq
What makes an LLM-as-judge trustworthy?
- [ ] using the same prompt as the system under test
- [x] a specific rubric, and checking its verdicts against human judgements
- [ ] asking it for a score from 1 to 100
- [ ] running it at maximum length
> A judge is a model too; it needs its own validation.

### mcq
A prompt change moves accuracy from 80% to 85% on 20 cases. What do you conclude?
- [ ] ship it, it's 5 points better
- [x] that is one case flipping; read which cases changed and grow the set before deciding
- [ ] the eval is broken
- [ ] revert it
> Small samples make small differences noise.

### output
What does this print?
```python
pairs = [("a", "a"), ("b", "c"), ("c", "c"), ("a", "b")]
acc = sum(w == g for w, g in pairs) / len(pairs)
print(f"{acc:.0%}", sum(w != g for w, g in pairs))
```
= 50% 2
> `True` counts as 1, so summing comparisons counts matches.

### code
Write `per_label(pairs)`: `pairs` is a list of `(expected, got)` labels. Return a dict mapping each **expected** label to `(correct, total)`, so you can see which labels fail most.
```python test
pairs = [("billing", "billing"), ("billing", "other"), ("shipping", "shipping"), ("medical", "other")]
assert per_label(pairs) == {"billing": (1, 2), "shipping": (1, 1), "medical": (0, 1)}, per_label(pairs)
assert per_label([]) == {}
```
```python model
def per_label(pairs):
    out = {}
    for want, got in pairs:
        correct, total = out.get(want, (0, 0))
        out[want] = (correct + (want == got), total + 1)
    return out
```
> An overall score hides a label that fails every time; break it down.
