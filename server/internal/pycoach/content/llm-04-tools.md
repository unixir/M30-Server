---
id: toolcalls
track: llm
title: Tool calling: the agent loop
area: llm
minutes: 9
---
A model can't look up an order or send an email. With **tool calling** you describe functions (a name, a description and a JSON schema for the input); the model answers with a request to call one; **your code runs it** and sends the result back; the model continues. Repeat until it gives a final answer. That loop is the core of every "agent".

## The loop, offline

```python
import json

def get_order(order_id):
    orders = {"A1": {"status": "shipped", "eta": "2026-03-04"}}
    if order_id not in orders:
        raise ValueError(f"no order {order_id}")
    return orders[order_id]

TOOLS = {"get_order": get_order}
TOOL_SCHEMAS = [{
    "name": "get_order",
    "description": "Look up an order's status and delivery date by its id, e.g. A1.",
    "input_schema": {"type": "object", "properties": {"order_id": {"type": "string"}}, "required": ["order_id"]},
}]

def fake_model(messages, tools):          # stands in for the API; a real model decides this itself
    last = messages[-1]["content"]
    if isinstance(last, str):             # a fresh question: ask for two tool calls
        return {"stop_reason": "tool_use", "content": [
            {"type": "text", "text": "Let me check both."},
            {"type": "tool_use", "id": "tu_1", "name": "get_order", "input": {"order_id": "A1"}},
            {"type": "tool_use", "id": "tu_2", "name": "get_order", "input": {"order_id": "Z9"}},
        ]}
    results = {r["tool_use_id"]: r for r in last}  # dict comprehension: results keyed by tool_use_id
    a1 = json.loads(results["tu_1"]["content"])
    return {"stop_reason": "end_turn", "content": [{"type": "text",
        "text": f"A1 is {a1['status']}, arriving {a1['eta']}. Z9: {results['tu_2']['content']}."}]}

def run(question, max_turns=5):
    messages = [{"role": "user", "content": question}]
    for _ in range(max_turns):  # _ is an unused loop variable: at most max_turns rounds
        resp = fake_model(messages, TOOL_SCHEMAS)
        messages.append({"role": "assistant", "content": resp["content"]})
        if resp["stop_reason"] != "tool_use":
            return "".join(b["text"] for b in resp["content"] if b["type"] == "text")
        results = []
        for block in resp["content"]:
            if block["type"] != "tool_use":
                continue
            try:
                out = json.dumps(TOOLS[block["name"]](**block["input"]))  # **block["input"] spreads the model's arguments into the call
                results.append({"type": "tool_result", "tool_use_id": block["id"], "content": out})
            except Exception as e:                                  # report errors, don't crash
                results.append({"type": "tool_result", "tool_use_id": block["id"], "content": str(e), "is_error": True})
        messages.append({"role": "user", "content": results})      # all results in one message
    raise RuntimeError("too many turns")

print(run("Where are orders A1 and Z9?"))
```
```output
A1 is shipped, arriving 2026-03-04. Z9: no order Z9.
```

- The assistant's tool requests go into the history **as returned**, followed by one `user` message holding a `tool_result` for **every** `tool_use` id.
- A model may ask for several tools at once: run them (in parallel if you like) and return all the results together.
- A failing tool returns its error with `is_error`, so the model can try another id or explain, instead of the whole request crashing.
- `max_turns` stops a confused model from looping forever on your bill.

## With a real SDK

```python norun
resp = client.messages.create(model="claude-opus-5-5", max_tokens=4096, tools=TOOL_SCHEMAS, messages=messages)
while resp.stop_reason == "tool_use":
    messages.append({"role": "assistant", "content": resp.content})
    messages.append({"role": "user", "content": [run_tool(b) for b in resp.content if b.type == "tool_use"]})
    resp = client.messages.create(model="claude-opus-5-5", max_tokens=4096, tools=TOOL_SCHEMAS, messages=messages)
```

SDKs also ship a "tool runner" helper that writes this loop for you from decorated Python functions.

## Designing tools

- **Descriptions are prompts.** Say what the tool does, when to use it, what the inputs mean, and what it returns.
- **Validate inputs** like any API request: the model can send a wrong id or a missing field. `strict` schemas help.
- Keep results small and relevant; a 2 MB JSON dump wastes context and money.
- Separate **read** tools from tools with **side effects** (refunds, emails, deletes); the latter need limits or human approval.

## Quiz

### mcq
When does the tool loop continue?
- [ ] while the reply contains any text
- [x] while the model stops with `stop_reason == "tool_use"`
- [ ] for a fixed five turns
- [ ] until the user types "stop"
> Any other stop reason means the model has finished (or was cut off).

### mcq
A tool raises an exception. What should the loop do?
- [ ] crash the request
- [ ] skip that tool call silently
- [x] send a `tool_result` with the error message and `is_error`, so the model can adapt
- [ ] retry the tool forever
> Errors are information the model can act on.

### mcq
The model returns two `tool_use` blocks in one reply. How do you respond?
- [ ] run only the first
- [ ] send two separate user messages, one per result
- [x] run both and return both `tool_result` blocks in a single user message
- [ ] ask the model to choose one
> Every tool_use id needs its result, together in the next user message.

### mcq
Why cap the number of turns?
- [ ] the API allows at most five
- [x] to stop runaway loops that burn time and money
- [ ] to make the answers shorter
- [ ] tools time out otherwise
> Agents can get stuck repeating a call; a cap turns that into a clear error.

### output
What does this print?
```python
TOOLS = {"add": lambda a, b: a + b, "neg": lambda x: -x}
calls = [{"name": "add", "input": {"a": 2, "b": 3}}, {"name": "neg", "input": {"x": 4}}, {"name": "mul", "input": {}}]
for c in calls:
    fn = TOOLS.get(c["name"])
    print(fn(**c["input"]) if fn else f"unknown tool {c['name']}")
```
= 5
= -4
= unknown tool mul
> Dispatch by name from a dict, and handle names you don't know.

### code
Write `run_tools(content, tools)`: `content` is the assistant's list of blocks, `tools` maps names to functions. For each `tool_use` block, in order, return `{"type": "tool_result", "tool_use_id": id, "content": json.dumps(result)}`. If the tool is unknown or raises, return `{"type": "tool_result", "tool_use_id": id, "content": <error message>, "is_error": True}` instead. Ignore other blocks.
```python test
tools = {"add": lambda a, b: a + b, "boom": lambda: 1 / 0}
content = [{"type": "text", "text": "hi"},
           {"type": "tool_use", "id": "1", "name": "add", "input": {"a": 1, "b": 2}},
           {"type": "tool_use", "id": "2", "name": "boom", "input": {}},
           {"type": "tool_use", "id": "3", "name": "nope", "input": {}}]
r = run_tools(content, tools)
assert [x["tool_use_id"] for x in r] == ["1", "2", "3"], r
assert r[0] == {"type": "tool_result", "tool_use_id": "1", "content": "3"}, r[0]
assert r[1]["is_error"] is True and r[2]["is_error"] is True, r
assert all(x["type"] == "tool_result" and isinstance(x["content"], str) for x in r), r
assert run_tools([{"type": "text", "text": "x"}], tools) == []
```
```python model
import json

def run_tools(content, tools):
    results = []
    for b in content:
        if b["type"] != "tool_use":
            continue
        try:
            if b["name"] not in tools:
                raise LookupError(f"unknown tool {b['name']}")
            out = json.dumps(tools[b["name"]](**b["input"]))
            results.append({"type": "tool_result", "tool_use_id": b["id"], "content": out})
        except Exception as e:
            results.append({"type": "tool_result", "tool_use_id": b["id"], "content": str(e), "is_error": True})
    return results
```
> This is the body of every agent loop: dispatch, serialise, and turn failures into results.
