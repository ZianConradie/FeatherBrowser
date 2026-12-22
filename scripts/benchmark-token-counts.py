"""Benchmark-only tokenizer counts for a quality export. Requires tiktoken==0.14.0."""
import json
import sys
import tiktoken

encoding = tiktoken.get_encoding("cl100k_base")
with open(sys.argv[1], encoding="utf-8") as source:
    records = json.load(source)
for record in records:
    print(json.dumps({
        "name": record["name"], "encoding": encoding.name,
        "source_chars": len(record["source"]), "output_chars": len(record["output"]),
        "source_tokens": len(encoding.encode(record["source"], disallowed_special=())),
        "output_tokens": len(encoding.encode(record["output"], disallowed_special=())),
    }, sort_keys=True))
