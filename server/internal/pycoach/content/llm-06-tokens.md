---
id: tokens
track: llm
title: Tokens, context windows and cost
area: llm
minutes: 7
---
Models read and write **tokens**: chunks of text, often a word or part of one. Everything is measured in them: the **context window** (how much the model can see at once, input plus output), the **max_tokens** limit on the reply, your **rate limits** and your **bill**.

## Estimating and costing

```python
def estimate_tokens(text):
    return max(1, round(len(text) / 4))        # rule of thumb for English; code and other languages differ

PRICE = {"input": 4.00, "output": 20.00}        # dollars per million tokens (example rates)

def cost(input_tokens, output_tokens):
    return (input_tokens * PRICE["input"] + output_tokens * PRICE["output"]) / 1_000_000  # 1_000_000: the underscores are only for readability

doc = "word " * 3000  # str * n repeats the string
print(estimate_tokens(doc))
print(f"${cost(120_000, 2_000):.4f} per call, ${cost(120_000, 2_000) * 10_000:,.2f} for 10k calls")  # :.4f = 4 decimals, :,.2f = thousands separators
```
```output
3750
$0.5200 per call, $5,200.00 for 10k calls
```

- Each model family has its **own tokenizer**, so the same text is a different number of tokens on different models. For real numbers use the provider's counter (Anthropic: `client.messages.count_tokens(model=..., messages=...)`) or the `usage` field every response returns.
- Output tokens cost several times more than input. A long prompt with a short answer is cheap per call but adds up at volume: always multiply by the call count.
- Log `usage` per request with a feature name; that is how you find out where the money goes.

## Fitting a conversation into a budget

Long chats eventually exceed the budget you want to spend (or the window). The simplest strategy keeps the newest messages that fit, and makes sure the history still starts with a user turn:

```python
def estimate_tokens(text):
    return max(1, round(len(text) / 4))

def fit_history(messages, budget):
    kept, used = [], 0
    for m in reversed(messages):                   # newest first
        t = estimate_tokens(m["content"])
        if used + t > budget:
            break
        kept.append(m)
        used += t
    kept.reverse()  # reverse() flips the list in place
    while kept and kept[0]["role"] != "user":      # the API wants a user turn first
        kept.pop(0)  # pop(0) removes the first item
    return kept

msgs = [{"role": r, "content": c} for r, c in [
    ("user", "a" * 400), ("assistant", "b" * 400), ("user", "c" * 40), ("assistant", "d" * 200), ("user", "e" * 20)]]  # "a" * 400 = 400 letters
print([(m["content"][0], estimate_tokens(m["content"])) for m in msgs])
print([m["content"][0] for m in fit_history(msgs, budget=200)])
```
```output
[('a', 100), ('b', 100), ('c', 10), ('d', 50), ('e', 5)]
['c', 'd', 'e']
```

Other strategies, from simple to clever:

- **Summarise** old turns into a short note and keep that instead of the full text.
- **Retrieve** only the relevant documents rather than pasting everything (the RAG topic).
- **Prompt caching**: when many calls share a long identical prefix (system prompt, tool definitions, a big document), the provider can cache it, and cached input is much cheaper and faster. Keep the stable part first and the changing part last.
- Bigger context windows (hundreds of thousands of tokens and more) make all of this less urgent, not unnecessary: a full window is slow and expensive on every call.

## Quiz

### mcq
What is a token?
- [ ] always exactly one word
- [ ] always exactly one character
- [x] a chunk of text, often a word or word piece, defined by the model's tokenizer
- [ ] one API request
> Different models split the same text differently.

### mcq
What is the most accurate way to know how many tokens a prompt uses on a given model?
- [ ] `len(text) / 4`
- [ ] count the words
- [x] the provider's token-counting endpoint for that model, or the `usage` in its responses
- [ ] another provider's tokenizer library
> Estimates are fine for planning; real counts come from the model's own tokenizer.

### mcq
When does prompt caching help most?
- [ ] every call has a completely different prompt
- [x] many calls share the same long prefix, such as a system prompt and documents
- [ ] the output is long
- [ ] the model is small
> Only an identical prefix can be reused, so put stable content first.

### output
What does this print?
```python
def cost(inp, out, pin=3.0, pout=15.0):
    return (inp * pin + out * pout) / 1_000_000
print(round(cost(10_000, 1_000), 4), round(cost(0, 1_000_000), 2))
```
= 0.045 15.0
> Prices are per million tokens: 10,000 × 3 + 1,000 × 15 = 45,000 millionths of a dollar.

### code
Write `pack(texts, max_tokens, count)`: group `texts` in order into batches for bulk requests. Each batch's total `count(text)` must stay at most `max_tokens`; start a new batch when the next text wouldn't fit. A single text bigger than `max_tokens` goes into a batch of its own. Return a list of lists.
```python test
assert pack(["aa", "bbb", "c", "dddd", "ee"], 5, len) == [["aa", "bbb"], ["c", "dddd"], ["ee"]]
assert pack(["toolongtext", "a", "b"], 5, len) == [["toolongtext"], ["a", "b"]]
assert pack([], 5, len) == []
assert pack(["x"] * 4, 2, len) == [["x", "x"], ["x", "x"]]
```
```python model
def pack(texts, max_tokens, count):
    batches, current, used = [], [], 0
    for text in texts:
        n = count(text)
        if current and used + n > max_tokens:
            batches.append(current)
            current, used = [], 0
        current.append(text)
        used += n
    if current:
        batches.append(current)
    return batches
```
> Passing `count` in lets you use `len` in tests and a real token counter in production.
