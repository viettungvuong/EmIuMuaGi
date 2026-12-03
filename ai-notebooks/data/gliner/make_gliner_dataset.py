"""Writes gliner_ner.json: made-up texts with the item names in them marked, for fine-tuning
GLiNER (finetune_gliner.ipynb) on the app's own kinds of things:

  food, drink, dish, cuisine, clothing, shoes, cosmetics, book, toy, gift, product, brand, restaurant
  not considered   generic words: đồ ăn, đồ ăn tươi, đồ ăn hơi nguội, đồ uống, món, hàng, quà...
  non object       what isn't a thing to buy: people (em, anh, shipper), places, times, apps, colours

recommend.ipynb keeps what's found under the first thirteen and drops the last two. The texts are
like what it reads: the items' names on their own ("Trà sữa matcha", "Bún bò Huế O Xuân"),
reviews made the way make_datasets.py makes them ("Ngon nha, đồ ăn tươi, em mê đồ ngọt mà"), and
notes about buying things ("Tối qua anh mua trà sữa ở Phúc Long cho em").

One example is GLiNER's training format: the text split into words as GLiNER splits it, and each
entity as [first word, last word, label]:

  {"tokenized_text": ["Ngon", "nha", ",", "đồ", "ăn", "tươi", ...], "ner": [[3, 5, "not considered"], ...]}

  python3 make_gliner_dataset.py [rows]     (default 6000)
"""

import json
import os
import random
import re
import sys

# make_datasets.py, the items and people everything is made from, is in ../recommend
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "recommend"))
from make_datasets import (CITIES, CLOTHES, CLOTHES_BRANDS, COLORS, DRINKS, EN, EN_TAGS, FOOD, FOOD_MENU, LOCAL_DISHES,
                           NICKNAMES, OTHER_SHOPS, OTHERS, RESTAURANT_CHAINS, VI)

rng = random.Random(2029)

LABELS = ["food", "drink", "dish", "cuisine", "clothing", "shoes", "cosmetics", "book", "toy", "gift", "product", "brand",
          "restaurant", "not considered", "non object"]
WORD = re.compile(r"\w+(?:[-_]\w+)*|\S")  # GLiNER's own word splitter (WhitespaceTokenSplitter)

# ---------------------------------------------------------------- what each thing is
FOOD_KIND = {kind: "drink" for kind in DRINKS} | {"dessert": "food", "snack": "food", "bakery": "food",
                                                 "meal": "dish", "asian": "dish", "fastfood": "dish"}
TAG_LABEL = {
    "trà sữa": "drink", "cà phê": "drink", "matcha": "drink", "trà trái cây": "drink", "đồ ngọt": "food", "bánh ngọt": "food",
    "đồ cay": "food", "đồ ăn vặt": "food", "đồ chiên": "food", "hải sản": "food", "phô mai": "food", "socola": "food",
    "lẩu": "dish", "đồ nướng": "dish", "đồ Hàn": "cuisine", "đồ Nhật": "cuisine", "đồ Tây": "cuisine", "đồ Thái": "cuisine",
    "đồ Trung": "cuisine", "món Việt": "cuisine", "healthy": "cuisine",
    "đồ basic": "clothing", "váy": "clothing", "streetwear": "clothing", "đồ công sở": "clothing", "đồ màu tối": "clothing",
    "giày sneaker": "shoes", "túi xách": "product", "màu pastel": "non object",
    "mỹ phẩm": "cosmetics", "nước hoa": "cosmetics", "gấu bông": "gift", "đồ công nghệ": "product", "sách": "book",
    "đồ decor": "product", "phụ kiện": "product",
}
OTHER_CATEGORY = {"Mỹ phẩm": "cosmetics", "Quà tặng": "gift", "Đồ trang trí": "product", "Đồ chơi": "toy", "Điện tử": "product",
                  "Phụ kiện": "product", "Trang sức": "product", "Đồ dùng": "product", "Văn phòng phẩm": "product", "Sách": "book"}
# The catalogue has few of these: some more, so each kind has enough names to learn from
EXTRA = {
    "toy": ["Xe điều khiển từ xa", "Búp bê Barbie", "Bộ Lego Technic", "Rubik 3x3", "Đồ chơi lắp ráp", "Board game Ma Sói", "Mô hình Gundam"],
    "book": ["Sách 'Đắc nhân tâm'", "Tiểu thuyết 'Mắt biếc'", "Truyện tranh 'Conan'", "Sách 'Tuổi trẻ đáng giá bao nhiêu'"],
    "gift": ["Thiệp handmade", "Khung ảnh khắc tên", "Gấu bông Doraemon", "Bó hoa hồng", "Hoa sáp hộp tim"],
    "cosmetics": ["Toner Klairs", "Kem dưỡng ẩm", "Nước tẩy trang Bioderma", "Phấn má hồng", "Mascara", "Son Black Rouge"],
}

NAMES = {label: set() for label in LABELS}  # label -> names
for entry in FOOD_MENU:
    NAMES[FOOD_KIND[entry["kind"]]].add(entry["name"])
for name, _, _, mains in RESTAURANT_CHAINS:
    NAMES["restaurant"].add(name)
    NAMES["dish"].update(mains)
for dish, _, _, mains in LOCAL_DISHES:
    NAMES["restaurant"].update(f"{dish} {nickname}" for nickname in NICKNAMES)
    NAMES["dish"].update([dish, *mains])
for name, _, size_kind, brands, _ in CLOTHES:
    NAMES["shoes" if size_kind == "shoes" else "product" if name.startswith(("Túi", "Balo")) else "clothing"].add(name)
    NAMES["brand"].update(b for b in brands or [] if b != "Local Brand")
for name, _, category, _, _ in OTHERS:
    NAMES[OTHER_CATEGORY[category]].add(name)
for label, names in EXTRA.items():
    NAMES[label].update(names)
for kind, (shops, _, _) in FOOD.items():  # drink, cake and dessert shops are brands; the others places to eat
    NAMES["brand" if FOOD_KIND[kind] in ("drink",) or kind in ("bakery", "dessert") else "restaurant"].update(shops)
NAMES["brand"].update(b for brands in CLOTHES_BRANDS.values() for b in brands if b != "Local Brand")
APPS = ["Shopee", "Lazada", "Tiki", "TikTok Shop", "ShopeeFood", "GrabFood", "Be"]
NAMES["brand"].update(s for shops in OTHER_SHOPS.values() for s in shops if s not in APPS)
NAMES["brand"] -= NAMES["restaurant"]  # a chain that's also a place to eat (Dookki) is a restaurant
NAMES = {label: sorted(names) for label, names in NAMES.items()}

CUISINES = ["đồ Hàn", "món Hàn", "đồ Nhật", "món Nhật", "đồ Tây", "món Âu", "đồ Thái", "món Thái", "đồ Trung", "món Việt",
            "ẩm thực Hàn Quốc", "ẩm thực Nhật Bản", "đồ chay"]
CUISINES_EN = ["Korean food", "Japanese food", "Thai food", "Western food", "Chinese food", "Vietnamese food", "Italian food"]

# Generic words, not worth keeping: the user's own examples and the like
GENERIC = ["đồ ăn", "đồ uống", "món ăn", "thức ăn", "món", "đồ", "hàng", "sản phẩm", "quà", "quần áo", "đồ ăn thức uống", "món chính"]
STATES = ["tươi", "hơi nguội", "nguội", "nóng hổi", "nguội ngắt", "nhà làm", "hơi nguội rồi"]
GENERIC_STATE = [f"{g} {s}" for g in ["đồ ăn", "thức ăn", "món ăn", "đồ uống"] for s in STATES]
GENERIC_EN = ["food", "the food", "drinks", "stuff", "the meal", "fresh food", "cold food"]

PEOPLE = ["em", "anh", "chị", "mình", "mẹ", "bố", "người yêu", "bạn thân", "đồng nghiệp", "cả nhà", "nhóm bạn", "shipper", "chủ quán", "nhân viên"]
PEOPLE_EN = ["my girlfriend", "my boyfriend", "babe", "my mom", "my best friend", "the staff", "the delivery guy"]
PLACES = sorted({city for city in CITIES} | {district for streets in CITIES.values() for _, district in streets}
                | {f"đường {street}" for streets in CITIES.values() for street, _ in streets} | {"chợ đêm", "gần nhà", "gần công ty", "trung tâm thương mại"})
TIMES = ["tối qua", "hôm qua", "cuối tuần", "sáng nay", "trưa nay", "dịp sinh nhật", "ngày Valentine", "tháng trước", "tối thứ sáu"]
COLOURS = [f"màu {c.lower()}" for c in COLORS]

# Words in fixed text (review phrases, templates) marked wherever they turn up, longest first. A None label keeps a
# phrase unmarked, so "hàng" in "giao hàng" isn't taken for a generic "hàng".
PHRASES = sorted(
    [(g, "not considered") for g in GENERIC + GENERIC_STATE + ["fresh food", "food", "drinks", "stuff"]]
    + [(p, "non object") for p in ["em", "anh", "chị", "mình", "babe", "nhân viên", "shipper", "staff", "delivery guy"]]
    + [(p, None) for p in ["giao hàng", "đặt hàng", "nhà hàng", "cửa hàng", "khách hàng", "đồ chơi", "Korean food", "street food"]],
    key=lambda p: -len(WORD.findall(p[0])),
)


def mark_fixed(text: str) -> list[tuple[str, str | None]]:
    """Fixed text split into pieces, each a known phrase with its label or a word left unmarked"""
    words, pieces, i = WORD.findall(text), [], 0
    while i < len(words):
        for phrase, label in PHRASES:
            n = len(WORD.findall(phrase))
            if [w.lower() for w in words[i:i + n]] == [w.lower() for w in WORD.findall(phrase)]:
                pieces.append((" ".join(words[i:i + n]), label))
                i += n
                break
        else:
            pieces.append((words[i], None))
            i += 1
    return pieces


# ---------------------------------------------------------------- slots: what fills a {slot}, and its label
def lower_first(name: str) -> str:
    return name[:1].lower() + name[1:] if rng.random() < 0.6 else name


SLOTS = {
    **{label: (lambda label=label: (lower_first(rng.choice(NAMES[label])), label))
       for label in ["food", "drink", "dish", "clothing", "shoes", "cosmetics", "book", "toy", "gift", "product"]},
    "brand": lambda: (rng.choice(NAMES["brand"]), "brand"),
    "restaurant": lambda: (rng.choice(NAMES["restaurant"]), "restaurant"),
    "cuisine": lambda: (rng.choice(CUISINES), "cuisine"),
    "cuisine_en": lambda: (rng.choice(CUISINES_EN), "cuisine"),
    "tag": lambda: (lambda t: (t, TAG_LABEL[t]))(rng.choice(sorted(TAG_LABEL))),
    "tag_en": lambda: (lambda t: (EN_TAGS[t], TAG_LABEL[t]))(rng.choice(sorted(TAG_LABEL))),
    "generic": lambda: (rng.choice(GENERIC), "not considered"),
    "generic_state": lambda: (rng.choice(GENERIC_STATE), "not considered"),
    "generic_en": lambda: (rng.choice(GENERIC_EN), "not considered"),
    "person": lambda: (rng.choice(PEOPLE), "non object"),
    "person_en": lambda: (rng.choice(PEOPLE_EN), "non object"),
    "place": lambda: (rng.choice(PLACES), "non object"),
    "time": lambda: (rng.choice(TIMES), "non object"),
    "app": lambda: (rng.choice(APPS), "non object"),
    "colour": lambda: (rng.choice(COLOURS), "non object"),
    "colour_word": lambda: (rng.choice(COLORS).lower(), "non object"),  # after a fixed "màu": "màu {color} xinh"
}

NOTES = [  # notes about buying things, as people write them
    "{time} {person} mua {drink} ở {brand} cho {person}.",
    "{time} {person} rủ {person} đi ăn {dish} ở {restaurant}, {generic_state} nên hơi tiếc.",
    "Đặt {dish} trên {app}, {generic_state}.",
    "{person} tặng {person} {gift} {time}.",
    "Mua {cosmetics} ở {brand}, {person} dùng thấy ổn.",
    "{person} thích {cuisine} nhất, đặc biệt là {dish}.",
    "Quán {restaurant} có {dish} ngon nhưng {generic} hơi đắt.",
    "Mua {shoes} {brand} trên {app} giá tốt.",
    "{clothing} của {brand} mặc rất thoải mái.",
    "{person} đọc xong {book} rồi, mua thêm ở {brand} đi.",
    "Mua {toy} cho {person} ở {brand}.",
    "Lần sau mua {product} ở {brand} nha {person}.",
    "{generic} ở đây bình thường, chỉ có {drink} là ngon.",
    "Thèm {food} quá, {person} mua giúp với.",
    "Ở {place} có {restaurant} bán {dish} ngon lắm.",
    "{person} không ăn được {tag}, đừng mua {dish} nha.",
    "Combo {dish} và {drink} ở {restaurant} giá hời.",
    "{person} mê {tag} nhưng không thích {tag}.",
    "{time} {person} đi {place} mua {clothing} và {shoes}.",
    "Ăn {dish} xong uống thêm {drink}, {generic} ở {restaurant} lúc nào cũng tươi.",
    "{gift} và {cosmetics} là {generic} {person} thích nhất.",
    "{generic_state}, không giống {dish} ở {restaurant} chút nào.",
    "Mua {food} ở {brand} về làm {generic} cho {person}.",
    "{drink} {colour} nhìn xinh nhưng {generic} hơi ngọt.",
    "Mặc {clothing} {colour} với {shoes} rất hợp.",
    "Ship {product} từ {app} về {place} mất 3 ngày.",
    "{person} hay ăn {cuisine} ở {restaurant} gần {place}.",
    "{generic} nào ở {brand} cũng đắt, trừ {drink}.",
    "{time} được {person} tặng {book} và {gift}.",
    "{person} muốn mua {cosmetics} với {product}.",
    "Đi {restaurant} gọi {dish}, {generic_state} quá.",
    "Thử {food} với {drink} ở {brand}, ổn áp.",
    "{tag} thì {person} chịu, {tag} thì ok.",
    "{time} {person} order {food} trên {app}.",
]
NOTES_EN = [
    "Got {drink} from {brand} for {person_en}.",
    "The {dish} at {restaurant} was great but the {generic_en} was cold.",
    "Bought {shoes} on {app}, fits well.",
    "{cuisine_en} is my thing, especially {dish}.",
    "Gave {person_en} {gift} and {cosmetics}.",
    "{person_en} loves {tag_en} but hates {tag_en}.",
    "Ordered {dish} on {app}, {generic_en} arrived late.",
    "{brand} has the best {drink}.",
    "Picked up {book} and {toy} for {person_en}.",
    "The {generic_en} here is fine, the {food} is the best part.",
]


def fill(template: str) -> list[tuple[str, str | None]]:
    """A template with its {slots} filled, as pieces: (text, label) for a slot, fixed text marked by mark_fixed"""
    pieces = []
    for i, part in enumerate(re.split(r"(\{\w+\})", template)):
        if i % 2:
            pieces.append(SLOTS[part[1:-1]]())
        elif part.strip():
            pieces += mark_fixed(part)
    if pieces:  # a sentence starts with a capital
        text, label = pieces[0]
        pieces[0] = (text[:1].upper() + text[1:], label)
    return pieces


def review(bank: dict) -> list[tuple[str, str | None]]:
    """A review put together as make_datasets.py does: an opener, reasons and maybe a closer"""
    en = bank is EN
    score = rng.choice([1, 2, 3, 4, 5])
    me, you = ("person_en", "person_en") if en else rng.choice([("em", "anh"), ("anh", "em")])
    reasons = []
    for _ in range(rng.choice([1, 2, 2, 3])):
        kind = rng.choice(["like", "dislike", "aspect", "aspect", "aspect"])
        if kind == "aspect":
            good, bad = bank["aspects"][rng.choice(sorted(bank["aspects"]))]
            reasons.append(rng.choice(good if score >= 3 else bad))
        else:
            reasons.append(rng.choice(bank[kind]))
    opener = rng.choice(bank["open"][score])
    closer = rng.choice(bank["close"][score]) if rng.random() < 0.5 else ""
    body = ", ".join(reasons)
    template = f"{opener}, {body}." if opener[-1].isalnum() else f"{opener} {body[:1].upper()}{body[1:]}."
    template += f" {closer}" if closer else ""
    # make_datasets.py's placeholders as slots here: {me} and {you} people, {tag} a taste, {main} a dish, {color} a colour
    template = (template.replace("{tag}", "{tag_en}" if en else "{tag}").replace("{main}", "{dish}").replace("{color}", "{colour_word}")
                .replace("{me}", "{%s}" % ("person_en" if en else "person")).replace("{you}", "{%s}" % ("person_en" if en else "person")))
    return fill(template)


def example(pieces: list[tuple[str, str | None]]) -> dict:
    """Pieces as GLiNER's training format: the words, and each marked piece as [first word, last word, label]"""
    words, ner = [], []
    for text, label in pieces:
        piece = WORD.findall(text)
        if label and piece:
            ner.append([len(words), len(words) + len(piece) - 1, label])
        words += piece
    return {"tokenized_text": words, "ner": ner}


if __name__ == "__main__":
    count = int(sys.argv[1]) if len(sys.argv) > 1 else 6000
    rows, seen = [], set()

    def add(pieces):
        row = example(pieces)
        key = " ".join(row["tokenized_text"])
        if key not in seen:
            seen.add(key)
            rows.append(row)

    # Every name on its own, as recommend.ipynb reads the items' names
    for label in LABELS[:13]:
        for name in NAMES[label]:
            add([(name, label)])
    names = len(rows)
    while len(rows) < count:
        r = rng.random()
        add(review(VI) if r < 0.35 else review(EN) if r < 0.45 else fill(rng.choice(NOTES)) if r < 0.9 else fill(rng.choice(NOTES_EN)))
    rng.shuffle(rows)

    out = os.path.join(os.path.dirname(os.path.abspath(__file__)), "gliner_ner.json")
    with open(out, "w", encoding="utf-8") as f:
        json.dump(rows, f, ensure_ascii=False)
    counts = {label: sum(e[2] == label for r in rows for e in r["ner"]) for label in LABELS}
    print(f"Wrote {len(rows)} examples ({names} names on their own) to {out}")
    print(", ".join(f"{label}: {n}" for label, n in counts.items()))
