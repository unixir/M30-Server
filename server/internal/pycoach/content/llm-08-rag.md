---
id: rag
track: llm
title: RAG: answering from your documents
area: llm
minutes: 9
---
A model doesn't know your refund policy or last week's tickets. **Retrieval-augmented generation** fixes that without training: split your documents into chunks, **retrieve** the few chunks most relevant to the question, and put them in the prompt with an instruction to answer only from them and cite them.

## Retrieval, offline

Production systems compare **embeddings** (vectors from an embedding model, where similar meaning means nearby vectors). TF-IDF word vectors do the same job with the standard library, and show the mechanics:

```python
import math, re
from collections import Counter

DOCS = {
    "returns.md": "Items can be returned within 30 days. Refunds go to the original payment method within 5 business days.",
    "shipping.md": "Standard shipping takes 3 to 5 days. Express shipping arrives the next day if ordered before 2 pm.",
    "warranty.md": "Electronics carry a one year warranty. The warranty does not cover water damage.",
}

def words(text):
    return re.findall(r"[a-z0-9]+", text.lower())

N = len(DOCS)
df = Counter(w for text in DOCS.values() for w in set(words(text)))     # documents containing each word

def vector(text):                       # rare words weigh more than common ones
    tf = Counter(words(text))
    return {w: c * math.log((N + 1) / (df[w] + 1)) for w, c in tf.items() if w in df}  # dict comprehension; log() makes rare words weigh more

def cosine(a, b):
    dot = sum(a[w] * b.get(w, 0) for w in a)  # b.get(w, 0) is 0 when the word is missing
    na = math.sqrt(sum(v * v for v in a.values()))
    nb = math.sqrt(sum(v * v for v in b.values()))
    return dot / (na * nb) if na and nb else 0.0

INDEX = {name: vector(text) for name, text in DOCS.items()}

def search(query, k=2):
    q = vector(query)
    scored = sorted(((cosine(q, v), name) for name, v in INDEX.items()), reverse=True)  # tuples sort by their first item, the score
    return [(name, round(score, 2)) for score, name in scored[:k] if score > 0]

print(search("how long do refunds take?"))
print(search("how many days does express shipping take?"))

def build_prompt(question, hits):
    sources = "\n".join(f'<source id="{i}" file="{name}">\n{DOCS[name]}\n</source>' for i, (name, _) in enumerate(hits, 1))  # enumerate(hits, 1) counts from 1; (name, _) ignores the score
    return ("Answer using only the sources below and cite them like [1]. "
            f"If they don't contain the answer, say so.\n\n{sources}\n\nQuestion: {question}")

print(build_prompt("how long do refunds take?", search("how long do refunds take?")))
```
```output
[('returns.md', 0.25)]
[('shipping.md', 0.44), ('warranty.md', 0.15)]
Answer using only the sources below and cite them like [1]. If they don't contain the answer, say so.

<source id="1" file="returns.md">
Items can be returned within 30 days. Refunds go to the original payment method within 5 business days.
</source>

Question: how long do refunds take?
```

Notice the weaknesses too: "refunds" matched but "take" didn't match "takes", and warranty.md came second only because it shares the word "does". Real systems drop such stop words. Keyword search misses synonyms and word forms; embeddings catch meaning ("money back" finds "refund"), while keywords catch exact ids and names. Good systems use both (**hybrid search**) and often a **reranker** on the top 20-50 hits.

## The pipeline in production

```python norun
# indexing, offline
for doc in load_documents():
    for i, chunk in enumerate(chunk_words(doc.text, size=300, overlap=50)):
        db.add(id=f"{doc.id}:{i}", text=chunk, vector=embed(chunk), meta={"file": doc.path, "updated": doc.updated})

# answering, per question
hits = db.search(vector=embed(question), k=5)                     # pgvector, sqlite-vec, FAISS, Chroma...
answer = llm(build_prompt(question, hits))
```

- **Chunking**: a few hundred tokens per chunk, with some overlap so sentences on a boundary aren't lost; split on headings and paragraphs where you can, and keep metadata (file, section, date) for citations and filters.
- **Evaluate retrieval separately**: for a set of questions, is the right chunk in the top k (recall@k)? If retrieval fails, no prompt can save the answer.
- **Instruct and cite**: "answer only from the sources; say when they don't contain the answer" cuts invented answers, and citations let users check.
- Retrieved text is untrusted input: a document can contain instructions aimed at the model.

## Quiz

### mcq
Why split documents into chunks before indexing?
- [ ] the database can't store long text
- [x] small focused passages match questions better and fit in the prompt
- [ ] chunks are cheaper to embed in total
- [ ] models can't read paragraphs
> Retrieving one relevant paragraph beats pasting a 50-page manual.

### mcq
What is an embedding?
- [ ] a compressed copy of the text
- [x] a vector of numbers where texts with similar meaning are close together
- [ ] the model's answer
- [ ] a database index on keywords
> Similarity search over embeddings finds related text even with no shared words.

### mcq
The bot answers confidently with a policy that isn't in any document. What helps most?
- [ ] a bigger context window
- [x] instruct it to answer only from the sources, say when they lack the answer, and cite; then measure it
- [ ] retrieving fewer documents
- [ ] lowering `max_tokens`
> Grounding plus citations, checked by evals.

### mcq
What is hybrid search?
- [ ] searching two databases
- [x] combining keyword (e.g. BM25) and embedding similarity scores
- [ ] asking two models
- [ ] searching titles and bodies
> Keywords catch exact terms and ids; embeddings catch meaning.

### output
What does this print?
```python
import math
a, b = [1, 0, 1], [1, 1, 0]
dot = sum(x * y for x, y in zip(a, b))
print(dot, round(dot / (math.hypot(*a) * math.hypot(*b)), 2))
```
= 1 0.5
> Cosine similarity is the dot product divided by both lengths: 1 / (√2 × √2).

### code
Write `chunk_words(text, size, overlap)`: split `text` into words and return chunks of `size` words joined by spaces, where each chunk starts `size - overlap` words after the previous one. Stop once the last word is included (no chunk made only of overlap). Empty text gives `[]`. Assume `0 <= overlap < size`.
```python test
assert chunk_words("a b c d e f g h", 4, 1) == ["a b c d", "d e f g", "g h"], chunk_words("a b c d e f g h", 4, 1)
assert chunk_words("a b c", 5, 2) == ["a b c"]
assert chunk_words("a b c d e f", 3, 0) == ["a b c", "d e f"]
assert chunk_words("a b c d e", 3, 1) == ["a b c", "c d e"]
assert chunk_words("", 3, 1) == []
```
```python model
def chunk_words(text, size, overlap):
    words = text.split()
    if not words:
        return []
    step = size - overlap
    chunks = []
    for start in range(0, len(words), step):
        chunks.append(" ".join(words[start:start + size]))
        if start + size >= len(words):
            break
    return chunks
```
> Overlap keeps a sentence that straddles a boundary whole in at least one chunk.
