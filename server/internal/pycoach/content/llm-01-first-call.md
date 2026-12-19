---
id: llmcall
track: llm
title: Calling a model: messages and responses
area: llm
minutes: 7
---
An LLM API is one HTTP endpoint: you send a **system prompt** and a list of **messages**, it sends back the model's reply, why it stopped, and how many **tokens** it used. Every provider's SDK has the same shape; this is Anthropic's:

```python norun
import anthropic

client = anthropic.Anthropic()            # reads ANTHROPIC_API_KEY from the environment
msg = client.messages.create(
    model="claude-opus-5-5",
    max_tokens=1024,
    system="You are a terse assistant for a logistics company.",
    messages=[{"role": "user", "content": "Summarise: parcel 42 left Pune at 09:10, due Goa tomorrow."}],
)
print(next(b.text for b in msg.content if b.type == "text"))  # next(generator) = the first matching block
print(msg.stop_reason, msg.usage.input_tokens, msg.usage.output_tokens)
```

- `content` is a **list of blocks** (text, thinking, tool calls), not one string. Pick out the `text` blocks.
- `max_tokens` caps the reply's length; it is not a target.
- Keep the API key in an environment variable or secret store, never in code.

## The API is stateless

The model remembers nothing between calls. A chat works by resending the whole conversation every time, so each turn costs more input tokens than the last. The lessons in this track use a **fake model** with the same shape, so everything runs offline:

```python
def fake_model(system, messages):                   # stands in for client.messages.create
    last = messages[-1]["content"]
    reply = f"You said {len(last.split())} words."
    words = sum(len(m["content"].split()) for m in messages) + len(system.split())  # sum() over a generator of word counts
    return {
        "role": "assistant",
        "content": [{"type": "text", "text": reply}],
        "stop_reason": "end_turn",
        "usage": {"input_tokens": words, "output_tokens": len(reply.split())},
    }

history = []

def ask(text):
    history.append({"role": "user", "content": text})
    resp = fake_model("Be brief.", history)
    reply = "".join(b["text"] for b in resp["content"] if b["type"] == "text")
    history.append({"role": "assistant", "content": reply})
    return reply, resp["usage"]

print(ask("Hello there"))
print(ask("What did I just say?"))
print(len(history), [m["role"] for m in history])
```
```output
('You said 2 words.', {'input_tokens': 4, 'output_tokens': 4})
('You said 5 words.', {'input_tokens': 13, 'output_tokens': 4})
4 ['user', 'assistant', 'user', 'assistant']
```

Messages alternate `user` and `assistant`. The system prompt sets the role, rules and context for the whole conversation.

## Always check why it stopped

```python
def handle(resp):
    match resp["stop_reason"]:
        case "end_turn":
            return resp["text"]
        case "max_tokens":
            return resp["text"] + " [truncated: raise max_tokens or ask for less]"
        case "tool_use":
            return "run the tool and send the result back"
        case other:  # case other: binds whatever is left
            return f"unexpected stop: {other}"

for r in [{"stop_reason": "end_turn", "text": "Done."},
          {"stop_reason": "max_tokens", "text": "The three causes are"},
          {"stop_reason": "refusal", "text": ""}]:
    print(handle(r))
```
```output
Done.
The three causes are [truncated: raise max_tokens or ask for less]
unexpected stop: refusal
```

`end_turn` is a normal finish; `max_tokens` means the answer was cut off; `tool_use` means the model wants you to run a tool (a later topic); some models can also stop with `refusal`. Code that just reads the text treats a truncated answer as a complete one.

Pricing is per million input and output tokens, output costing several times more. Bigger models are smarter, slower and dearer; newer models also take an **effort** setting that trades depth of reasoning for speed and cost.

## Quiz

### mcq
How does a chat app make the model "remember" earlier turns?
- [ ] the API keeps a session per API key
- [x] it sends the whole conversation history with every request
- [ ] the model is fine-tuned after each turn
- [ ] it uses cookies
> The API is stateless; history is your job.

### mcq
A reply comes back with `stop_reason == "max_tokens"`. What happened?
- [ ] the model finished normally
- [x] the output hit the `max_tokens` limit and was cut off
- [ ] the input was too long
- [ ] the account ran out of credit
> Raise `max_tokens`, ask for a shorter answer, or continue the reply in another call.

### mcq
Why does each turn of a long chat cost more than the one before?
- [ ] providers raise prices over time
- [x] the growing history is sent again as input tokens every turn
- [ ] output tokens accumulate
- [ ] the model gets slower
> Long chats need trimming or summarising (see the tokens topic).

### mcq
Where should the API key live?
- [ ] in the source, so it deploys with the code
- [ ] in the prompt
- [x] in an environment variable or secret store
- [ ] in a public config file
> A key in code ends up in git history and logs.

### output
What does this print?
```python
content = [{"type": "thinking", "thinking": ""}, {"type": "text", "text": "Hi"}, {"type": "text", "text": " there"}]
print(content[0].get("text"), "".join(b["text"] for b in content if b["type"] == "text"))
```
= None Hi there
> `content[0]` isn't text at all. Filter by block type instead of assuming position 0.

### code
Write `to_messages(turns)`: `turns` is a list of `(speaker, text)` pairs where speaker is `"me"` or `"bot"`. Return API messages with roles `user` and `assistant`, merging consecutive turns by the same speaker into one message joined with `"\n"` (APIs expect the roles to alternate).
```python test
assert to_messages([("me", "a"), ("me", "b"), ("bot", "c"), ("me", "d")]) == [
    {"role": "user", "content": "a\nb"},
    {"role": "assistant", "content": "c"},
    {"role": "user", "content": "d"},
]
assert to_messages([]) == []
assert to_messages([("bot", "x"), ("bot", "y")]) == [{"role": "assistant", "content": "x\ny"}]
```
```python model
def to_messages(turns):
    out = []
    for who, text in turns:
        role = "user" if who == "me" else "assistant"
        if out and out[-1]["role"] == role:
            out[-1]["content"] += "\n" + text
        else:
            out.append({"role": role, "content": text})
    return out
```
> Normalising your own data into the API's shape at one boundary keeps the rest of the code simple.
