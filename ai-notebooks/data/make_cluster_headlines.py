"""Writes cluster_headlines.csv: made-up chats for fine-tuning Qwen to name a cluster
(finetune_cluster_headline.ipynb). One row is one chat, a column per role:

  user        [{"cluster_item": "Trà sữa matcha", "rating": 5}, ...]
  assistant   ["Matcha", "Trà sữa"]

The user gives a cluster's items with their ratings (1 to 5), as JSON; the assistant
gives the cluster's headings, as a JSON list. A cluster is like the ones k-means makes:
items of one type around one to three themes (make_datasets.py's tags: trà sữa, đồ Hàn,
streetwear...), and now and then an item that doesn't fit. Its headings are the themes
it's liked for: a tag on at least MIN_SHARE of its items (and 2 or more) whose items average
at least LIKED stars, best rated first, at most MAX_HEADINGS. A cluster liked for nothing
gets an empty list.

  python3 make_cluster_headlines.py [rows]     (default 3000)
"""

import csv
import json
import os
import random
import sys
from collections import defaultdict

from make_datasets import CLOTHES, FOOD_MENU, LOCAL_DISHES, NICKNAMES, OTHERS, RESTAURANT_CHAINS, capitalize, keyword_tags

rng = random.Random(2028)

MIN_ITEMS, MAX_ITEMS = 4, 20  # items in a cluster
MIN_SHARE = 0.2  # a tag on fewer of the cluster's items than this doesn't name it
LIKED = 3.5  # average stars for a theme to be a heading
MAX_HEADINGS = 4
TYPE_WEIGHTS = {"food_and_drink": 4, "restaurant": 3, "clothes": 2, "others": 2}

# Every item there is, by type: {name: tags}
CATALOGUE = {
    "food_and_drink": {e["name"]: e["tags"] for e in FOOD_MENU},
    "restaurant": {name: set(tags) | keyword_tags(name) for name, _, tags, _ in RESTAURANT_CHAINS}
    | {f"{dish} {nick}": set(tags) | keyword_tags(dish) for dish, _, tags, _ in LOCAL_DISHES for nick in NICKNAMES},
    "clothes": {name: set(tags) for name, tags, *_ in CLOTHES},
    "others": {name: set(tags) for name, tags, *_ in OTHERS},
}
# Each type's tags -> the items that have them
BY_TAG = {
    kind: {tag: [n for n, tags in items.items() if tag in tags] for tag in sorted(set().union(*items.values()))}
    for kind, items in CATALOGUE.items()
}


def cluster() -> tuple[list[dict], list[str]]:
    """One cluster's items with their ratings, and its headings"""
    kind = rng.choices(list(TYPE_WEIGHTS), weights=list(TYPE_WEIGHTS.values()))[0]
    tags = {t: names for t, names in BY_TAG[kind].items() if len(names) >= 2}
    themes = rng.sample(sorted(tags), min(len(tags), rng.choice([1, 1, 2, 2, 3])))
    names = set()
    for theme in themes:
        names |= set(rng.sample(tags[theme], min(len(tags[theme]), rng.randint(2, 8))))
    strays = [n for n in CATALOGUE[kind] if n not in names]
    names |= set(rng.sample(strays, min(len(strays), rng.choice([0, 0, 1, 2]))))  # ones that don't fit
    names = rng.sample(sorted(names), min(len(names), MAX_ITEMS))
    if len(names) < MIN_ITEMS:
        return cluster()

    # How much each tag is liked, hidden: an item's rating is its tags' liking, give or take a star
    liking = {t: rng.choices([1.5, 2.5, 3.5, 4.2, 4.8], weights=[1, 2, 3, 4, 3])[0] for t in sorted(set().union(*(CATALOGUE[kind][n] for n in names)))}
    items = []
    for name in names:
        taste = sum(liking[t] for t in CATALOGUE[kind][name]) / len(CATALOGUE[kind][name])
        items.append({"cluster_item": name, "rating": max(1, min(5, round(taste + rng.gauss(0, 0.6))))})

    ratings = defaultdict(list)
    for item in items:
        for tag in CATALOGUE[kind][item["cluster_item"]]:
            ratings[tag].append(item["rating"])
    themes = [t for t, r in ratings.items() if len(r) >= 2 and len(r) >= MIN_SHARE * len(items) and sum(r) / len(r) >= LIKED]
    themes.sort(key=lambda t: (-sum(ratings[t]) / len(ratings[t]), -len(ratings[t]), t))
    return items, [capitalize(t) for t in themes[:MAX_HEADINGS]]


def chat(items: list[dict], headings: list[str]) -> dict:
    return {"user": json.dumps(items, ensure_ascii=False), "assistant": json.dumps(headings, ensure_ascii=False)}


if __name__ == "__main__":
    count = int(sys.argv[1]) if len(sys.argv) > 1 else 3000
    seen, rows = set(), []
    while len(rows) < count:
        row = chat(*cluster())
        if row["user"] not in seen:
            seen.add(row["user"])
            rows.append(row)
    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "cluster_headlines.csv")
    with open(out, "w", encoding="utf-8", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=["user", "assistant"])
        writer.writeheader()
        writer.writerows(rows)
    empty = sum(r["assistant"] == "[]" for r in rows)
    print(f"Wrote {len(rows)} chats to {out} ({empty} with no heading)")
