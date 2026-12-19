---
id: streaming
track: llm
title: Streaming responses
area: llm
minutes: 7
---
A long answer can take a minute to generate. **Streaming** sends it as it is produced, so a user sees the first words in about a second, and long generations don't hit HTTP timeouts. Under the hood it is **server-sent events (SSE)**: a long HTTP response made of `event:` / `data:` lines, one blank line between events.

## Reading an event stream

```python
import json

RAW = """event: message_start
data: {"type": "message_start", "message": {"usage": {"input_tokens": 12}}}

event: content_block_delta
data: {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "Hel"}}

event: content_block_delta
data: {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "lo!"}}

event: message_delta
data: {"type": "message_delta", "delta": {"stop_reason": "end_turn"}, "usage": {"output_tokens": 3}}

event: message_stop
data: {"type": "message_stop"}
"""

def sse_events(lines):
    event, data = None, []
    for line in lines:
        if line == "":                         # a blank line ends an event
            if data:
                yield event, json.loads("\n".join(data))  # yield: this function is a generator of (event, data) pairs
            event, data = None, []
        elif line.startswith("event:"):
            event = line[6:].strip()  # line[6:] = everything after "event:"
        elif line.startswith("data:"):
            data.append(line[5:].strip())
    if data:
        yield event, json.loads("\n".join(data))

text, stop = [], None
for name, ev in sse_events(RAW.splitlines()):
    if ev["type"] == "content_block_delta" and ev["delta"]["type"] == "text_delta":
        text.append(ev["delta"]["text"])
        print("delta:", repr(ev["delta"]["text"]))
    elif ev["type"] == "message_delta":
        stop = ev["delta"]["stop_reason"]
print("".join(text), stop)
```
```output
delta: 'Hel'
delta: 'lo!'
Hello! end_turn
```

These are the event types Anthropic's API sends; other providers differ in names but not in idea. The stop reason and the output token count arrive **at the end**, so check them after the stream finishes. An `error` event can arrive mid-stream: handle it like a failed request.

## With the SDK

```python norun
with client.messages.stream(model="claude-opus-5-5", max_tokens=64000, messages=messages) as stream:
    for text in stream.text_stream:
        print(text, end="", flush=True)
    final = stream.get_final_message()      # the complete message: content, stop_reason, usage
```

In a web app you pass the chunks on: FastAPI's `StreamingResponse` with an async generator, and the browser reads them with `fetch` and a stream reader (or `EventSource`).

## Stopping early

Streams are generators, so the consumer decides how much to read. Leaving the loop closes the connection, and the provider stops generating:

```python
def fake_stream(text):
    for word in text.split(" "):
        yield word + " "

shown = ""
for chunk in fake_stream("Streaming shows the first words in under a second instead of waiting for the whole answer"):
    shown += chunk
    if len(shown) > 40:
        break                       # the user pressed Stop
print(shown.strip())
```
```output
Streaming shows the first words in under
```

- Tool calls stream too: their JSON input arrives in pieces (`input_json_delta` with `partial_json`). **Collect every piece and parse once** when the block ends; a fragment isn't valid JSON.
- If the connection drops halfway, you have a partial answer: show it as incomplete and offer a retry, rather than treating it as finished.

## Quiz

### mcq
What is the main user-facing benefit of streaming?
- [ ] answers get cheaper
- [x] the first words appear almost immediately instead of after the whole answer is done
- [ ] answers get more accurate
- [ ] it uses fewer tokens
> Total time is similar; time to first token is far shorter.

### mcq
A tool call's input arrives as several `partial_json` fragments. How do you handle them?
- [ ] parse each fragment as it arrives
- [x] concatenate all fragments for that block and parse once when the block ends
- [ ] ignore all but the last fragment
- [ ] ask the model to resend the JSON
> Fragments like `{"order_` are not valid JSON on their own.

### mcq
In SSE, what separates one event from the next?
- [ ] a comma
- [x] a blank line
- [ ] a closing `}`
- [ ] a new HTTP response
> Each event is one or more `field: value` lines, then an empty line.

### output
What does this print?
```python
def stream():
    for t in ["a", "b", "c"]:
        print("gen", t)
        yield t

out = []
for t in stream():
    out.append(t.upper())
    if t == "b":
        break
print(out)
```
= gen a
= gen b
= ['A', 'B']
> The generator never produces `c`: breaking out stops it.

### code
Write `collect(events)`: `events` is an iterable of event dicts shaped like the lesson's. Return `(text, stop_reason, output_tokens)`: the concatenated `text_delta` texts (ignore other delta types such as `input_json_delta`), the stop reason from `message_delta`, and its `usage.output_tokens`. With no events, return `("", None, 0)`.
```python test
evs = [{"type": "message_start", "message": {"usage": {"input_tokens": 5}}},
       {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": "Hi"}},
       {"type": "content_block_delta", "index": 1, "delta": {"type": "input_json_delta", "partial_json": "{\"a\""}},
       {"type": "content_block_delta", "index": 0, "delta": {"type": "text_delta", "text": " you"}},
       {"type": "message_delta", "delta": {"stop_reason": "max_tokens"}, "usage": {"output_tokens": 9}},
       {"type": "message_stop"}]
assert collect(evs) == ("Hi you", "max_tokens", 9), collect(evs)
assert collect(iter(evs)) == ("Hi you", "max_tokens", 9)
assert collect([]) == ("", None, 0)
```
```python model
def collect(events):
    parts, stop, out = [], None, 0
    for ev in events:
        if ev["type"] == "content_block_delta" and ev["delta"]["type"] == "text_delta":
            parts.append(ev["delta"]["text"])
        elif ev["type"] == "message_delta":
            stop = ev["delta"].get("stop_reason")
            out = ev.get("usage", {}).get("output_tokens", out)
    return "".join(parts), stop, out
```
> Accumulate in a list and join once at the end; that also works for a generator you can only read once.
