import csv, glob, io, os, sqlite3
from datetime import datetime

def load_csv(path):
    with open(path, "rb") as f:
        raw = f.read().replace(b"\x00", b"")
    text = raw.decode("utf-8-sig", errors="replace")
    return list(csv.DictReader(io.StringIO(text), delimiter=";"))

def parse_dt(s):
    s = (s or "").strip()[:10]
    for fmt in ("%Y-%m-%d", "%d.%m.%Y"):
        try:
            return datetime.strptime(s, fmt).date()
        except ValueError:
            pass
    return None

def diff_360(d1, d2):
    if not d1 or not d2 or d2 <= d1:
        return 0
    y = d2.year - d1.year
    m = d2.month - d1.month
    d = d2.day - d1.day
    if d < 0:
        m -= 1
        d += 30
    if m < 0:
        y -= 1
        m += 12
    return y * 360 + m * 30 + d

def fmt_days(total_days):
    y = total_days // 360
    m = (total_days % 360) // 30
    d = total_days % 30
    return f"{y} л. {m} мес. {d} дн. ({total_days} дн.)"

employees = {}
for r in load_csv("./csv/lich_export.csv"):
    vid = (r.get("VNUT_N") or "").strip()
    if not vid:
        continue
    fio = " ".join(filter(None, [
        (r.get("FAM") or "").strip(),
        (r.get("IM") or "").strip(),
        (r.get("OTCH") or "").strip()
    ]))
    hired = parse_dt(r.get("DAT_DOG") or r.get("DATA_PR"))
    employees[vid] = {"fio": fio, "hired": hired, "days_before": 0, "periods": []}

db_exp = {}
if os.path.exists("data/vacations.db"):
    conn = sqlite3.connect("data/vacations.db")
    for row in conn.execute("SELECT last_name, first_name, middle_name, hired_at, experience FROM users"):
        fio = " ".join(filter(None, [row[0].strip(), row[1].strip(), (row[2] or "").strip()]))
        db_exp[fio.lower().replace("ё", "е")] = (parse_dt(row[3]), row[4])
    conn.close()

for path in sorted(glob.glob("./csv/kd_staj*.csv")):
    for r in load_csv(path):
        vid = (r.get("VNUT_N") or "").strip()
        if vid not in employees:
            continue
        if (r.get("PRIZ_N") or "").strip().upper() != "T":
            continue
        d_start = parse_dt(r.get("DATA_N") or r.get("DAT_N"))
        d_end = parse_dt(r.get("DATA_K") or r.get("DAT_K"))
        if not d_start:
            continue

        emp = employees[vid]
        norm_fio = emp["fio"].lower().replace("ё", "е")
        hired = db_exp[norm_fio][0] if norm_fio in db_exp and db_exp[norm_fio][0] else emp["hired"]
        if not hired or d_start >= hired:
            continue

        effective_end = min(d_end, hired) if d_end else hired
        days = diff_360(d_start, effective_end)
        if days > 0:
            emp["days_before"] += days
            emp["periods"].append((d_start, effective_end, days))

with open("initial_experience.txt", "w", encoding="utf-8") as out:
    for vid, emp in sorted(employees.items(), key=lambda x: x[1]["fio"]):
        fio = emp["fio"]
        norm_fio = fio.lower().replace("ё", "е")
        hired_str = str(emp["hired"] or "---")
        db_str = ""
        if norm_fio in db_exp:
            db_hired, db_days = db_exp[norm_fio]
            hired_str = str(db_hired or hired_str)
            db_str = f" | В БД: {db_days} дн."

        days_val = emp["days_before"]
        out.write(f"=== {fio} (VNUT_N: {vid}) | Принят: {hired_str} ===\n")
        out.write(f"  Стаж ДО приёма: {fmt_days(days_val)}{db_str}\n")
        for p_start, p_end, p_days in sorted(emp["periods"]):
            out.write(f"    - {p_start} .. {p_end}: {p_days} дн.\n")
        out.write("\n")