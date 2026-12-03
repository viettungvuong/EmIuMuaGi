"""Writes cluster_headline_chats.csv: made-up chats for fine-tuning Qwen to name a cluster
(finetune_cluster_headline.ipynb). One row is one chat, a column per role:

  user        [{"cluster_item": "Trà sữa matcha", "rating": 5}, ...]
  assistant   Mê matcha, thích trà sữa, không thích cà phê

The user gives a cluster's items with their ratings (1 to 5), as JSON; the assistant
gives a brief headline for it. A cluster is like the ones k-means makes: items of one
type around one to three themes (make_datasets.py's tags: trà sữa, đồ Hàn, streetwear...),
and now and then an item that doesn't fit; NEGATIVE_SHARE of the clusters are mostly rated
low. Its themes are the tags on at least MIN_SHARE
of its items (and 2 or more), and the headline says how each is rated, from its items'
average: loved ("Mê ...", LOVED stars or more), liked ("thích ...", LIKED or more), not
liked ("không thích ...", under DISLIKED), and so-so ("... tạm ổn") when that's all there is.

  python3 make_cluster_headlines.py [rows]     (default 3000)
"""

import csv
import json
import os
import random
import sys
from collections import defaultdict

# make_datasets.py, the items and people everything is made from, is in ../recommend
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "recommend"))
from make_datasets import CLOTHES, FOOD_MENU, LOCAL_DISHES, NICKNAMES, OTHERS, RESTAURANT_CHAINS, capitalize, keyword_tags

rng = random.Random(2028)

MIN_ITEMS, MAX_ITEMS = 4, 20  # items in a cluster
MIN_SHARE = 0.2  # a tag on fewer of the cluster's items than this isn't one of its themes
LOVED, LIKED, DISLIKED = 4.5, 3.8, 2.8  # average stars
TYPE_WEIGHTS = {"food_and_drink": 4, "restaurant": 3, "clothes": 2, "others": 2}
# How much a tag is liked, drawn per cluster: most clusters lean to liked, NEGATIVE_SHARE of them to not liked
LIKING = [1.5, 2.5, 3.5, 4.2, 4.8]
LIKING_WEIGHTS = {"positive": [1, 2, 3, 4, 3], "negative": [5, 4, 2, 1, 0.5]}
NEGATIVE_SHARE = 0.4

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


def joined(tags: list[str]) -> str:
    return tags[0] if len(tags) == 1 else ", ".join(tags[:-1]) + " và " + tags[-1]


def headline(ratings: dict[str, list[int]], size: int) -> str:
    """The cluster's themes and how they're rated, in a few words: "Mê matcha, không thích cà phê" """
    themes = [t for t, r in ratings.items() if len(r) >= 2 and len(r) >= MIN_SHARE * size]
    if not themes:  # nothing shared by enough of it: its most common tag
        themes = [max(ratings, key=lambda t: (len(ratings[t]), t))]
    average = {t: sum(ratings[t]) / len(ratings[t]) for t in themes}
    ranked = sorted(themes, key=lambda t: (-average[t], -len(ratings[t]), t))
    loved = [t for t in ranked if average[t] >= LOVED][:2]
    liked = [t for t in ranked if LIKED <= average[t] < LOVED][: 2 - len(loved)]
    disliked = [t for t in reversed(ranked) if average[t] < DISLIKED][:2]
    so_so = [t for t in ranked if DISLIKED <= average[t] < LIKED][:2]

    parts = []
    if loved:
        parts.append("mê " + joined(loved))
    if liked:
        parts.append("thích " + joined(liked))
    if not parts and so_so:
        parts.append(joined(so_so) + " tạm ổn")
    if disliked:
        parts.append("không thích " + joined(disliked))
    return capitalize(", ".join(parts))


def cluster() -> tuple[list[dict], str]:
    """One cluster's items with their ratings, and its headline"""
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
    weights = LIKING_WEIGHTS["negative" if rng.random() < NEGATIVE_SHARE else "positive"]
    liking = {t: rng.choices(LIKING, weights=weights)[0] for t in sorted(set().union(*(CATALOGUE[kind][n] for n in names)))}
    items = []
    for name in names:
        taste = sum(liking[t] for t in CATALOGUE[kind][name]) / len(CATALOGUE[kind][name])
        items.append({"cluster_item": name, "rating": max(1, min(5, round(taste + rng.gauss(0, 0.6))))})

    ratings = defaultdict(list)
    for item in items:
        for tag in CATALOGUE[kind][item["cluster_item"]]:
            ratings[tag].append(item["rating"])
    return items, headline(ratings, len(items))


def chat(items: list[dict], headline: str) -> dict:
    return {"user": json.dumps(items, ensure_ascii=False), "assistant": headline}


if __name__ == "__main__":
    count = int(sys.argv[1]) if len(sys.argv) > 1 else 3000
    seen, rows = set(), []
    while len(rows) < count:
        row = chat(*cluster())
        if row["user"] not in seen:
            seen.add(row["user"])
            rows.append(row)
    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "cluster_headline_chats.csv")
    with open(out, "w", encoding="utf-8", newline="") as f:
        writer = csv.DictWriter(f, fieldnames=["user", "assistant"])
        writer.writeheader()
        writer.writerows(rows)
    print(f"Wrote {len(rows)} chats to {out}")
