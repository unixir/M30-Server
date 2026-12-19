---
id: structured
track: llm
title: Structured output: getting JSON back
area: llm
minutes: 8
---
Most LLM features feed a program, not a person: a label, extracted fields, a list of actions. You want **JSON that matches a schema**, every time.

## Best: let the API enforce the schema

Most providers can constrain the output to a JSON schema. With Anthropic's SDK and a pydantic model:

```python norun
from typing import Literal
from pydantic import BaseModel

class Ticket(BaseModel):
    label: Literal["billing", "shipping", "medical", "other"]
    confidence: float
    summary: str

resp = client.messages.parse(
    model="claude-opus-5-5",
    max_tokens=1024,
    messages=[{"role": "user", "content": f"Classify this ticket:\n<ticket>{text}</ticket>"}],
    output_format=Ticket,
)
ticket = resp.parsed_output          # a validated Ticket instance
```

The schema guarantees the **shape**, not that the values are right: still check ranges and business rules, and handle a `refusal` or `max_tokens` stop.

## When you have to parse text

Older models, other providers or free-form prompts give you text that *contains* JSON, often wrapped in a code fence or a sentence:

```python
import json, re

def extract_json(text):
    m = re.search(r"```(?:json)?\s*(.*?)```", text, re.S)  # (?:json)? is a non-capturing group; re.S lets . match newlines
    if m:
        text = m.group(1)
    starts = [i for i in (text.find("{"), text.find("[")) if i != -1]  # positions of the first { or [, skipping -1 (not found)
    if not starts:
        raise ValueError("no JSON found")
    obj, _ = json.JSONDecoder().raw_decode(text[min(starts):])    # parse one value, ignore what follows
    return obj

print(extract_json('Sure! Here you go:\n```json\n{"label": "billing", "confidence": 0.9}\n```'))
print(extract_json('The answer is {"label": "shipping"} - hope that helps.'))
```
```output
{'label': 'billing', 'confidence': 0.9}
{'label': 'shipping'}
```

## Validate, then ask for a fix

When the JSON is invalid or breaks a rule, send the errors back and let the model correct itself, a bounded number of times:

```python
import json

REPLIES = iter([
    '{"label": "billing", "confidence": "high"}',
    '{"label": "billing", "confidence": 0.92}',
])
def fake_model(messages):              # stands in for the API call
    return next(REPLIES)

def validate(d):
    errors = []
    if d.get("label") not in {"billing", "shipping", "medical", "other"}:  # a set literal: fast membership test
        errors.append("label must be one of billing, shipping, medical, other")
    if not isinstance(d.get("confidence"), (int, float)) or not 0 <= d["confidence"] <= 1:  # 0 <= x <= 1 is a chained comparison
        errors.append("confidence must be a number from 0 to 1")
    return errors

def classify(ticket, attempts=3):
    messages = [{"role": "user", "content": f"Classify as JSON: {ticket}"}]
    for n in range(1, attempts + 1):
        reply = fake_model(messages)
        try:
            data = json.loads(reply)
            errors = validate(data)
        except json.JSONDecodeError as e:
            errors = [f"invalid JSON: {e.msg}"]
        if not errors:
            return data, n
        messages += [{"role": "assistant", "content": reply},  # += on a list appends both messages
                     {"role": "user", "content": "Fix these problems and reply with JSON only: " + "; ".join(errors)}]
    raise ValueError(errors)

print(classify("I was charged twice"))
```
```output
({'label': 'billing', 'confidence': 0.92}, 2)
```

- Give the model the schema or an example in the prompt, and name every allowed value.
- Validation errors make good feedback: specific, short, actionable.
- Cap the attempts; after that, fail visibly or route to a human.
- Another way to get structured output is a **tool** whose input schema is the shape you want (the next topic).

## Quiz

### mcq
What is the most reliable way to get schema-valid JSON from a model?
- [ ] ask politely in capital letters
- [x] use the provider's schema-constrained output (or a strict tool schema), then still validate the values
- [ ] set a low `max_tokens`
- [ ] parse the reply with a regex
> Constrained decoding fixes the shape; your code checks the meaning.

### mcq
The model's JSON fails validation. What is a good next step?
- [ ] retry the same request forever
- [x] send the specific errors back and ask for corrected JSON, with a retry limit
- [ ] silently fill in defaults
- [ ] switch to a smaller model
> Errors as feedback usually fix it in one round; the limit keeps costs bounded.

### mcq
What does `json.loads("{'a': 1}")` do?
- [ ] returns `{'a': 1}`
- [x] raises `JSONDecodeError`: JSON strings need double quotes
- [ ] returns `None`
- [ ] returns the string unchanged
> That's a Python dict literal, not JSON. Models produce it sometimes; that's why you validate.

### output
What does this print?
```python
import json
obj, end = json.JSONDecoder().raw_decode('{"a": [1, 2]} trailing text')
print(obj, end)
```
= {'a': [1, 2]} 13
> `raw_decode` parses one JSON value and returns where it stopped, so trailing prose doesn't matter.

### code
Write `parse_reply(text)`: the text may hold a JSON object on its own, inside a ```` ```json ```` fence, or inside prose. Return the object as a dict. It must have a string `name` and an integer `age`; raise `ValueError` if there's no JSON, the JSON is invalid, or the shape is wrong.
```python test
assert parse_reply('```json\n{"name": "Ann", "age": 31}\n```') == {"name": "Ann", "age": 31}
assert parse_reply('Here: {"name": "Bo", "age": 4, "x": 1} ok') == {"name": "Bo", "age": 4, "x": 1}
assert parse_reply('{"name": "Cy", "age": 9}') == {"name": "Cy", "age": 9}
for bad in ['no json here', '{"name": "Cy"}', '{"name": "Cy", "age": "4"}', '{"name": 1, "age": 4}', '{"name": "Cy", "age": }']:
    try:
        parse_reply(bad)
    except ValueError:
        pass
    else:
        raise AssertionError(bad)
```
```python model
import json
import re

def parse_reply(text):
    m = re.search(r"```(?:json)?\s*(.*?)```", text, re.S)
    if m:
        text = m.group(1)
    start = text.find("{")
    if start == -1:
        raise ValueError("no JSON object")
    data, _ = json.JSONDecoder().raw_decode(text[start:])    # JSONDecodeError is a ValueError
    if not isinstance(data.get("name"), str) or not isinstance(data.get("age"), int):
        raise ValueError("expected a string name and an integer age")
    return data
```
> Find, parse, check the shape: three steps between "the model said something" and "my code can use it".
