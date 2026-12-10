import csv
import glob
import os
import shutil
import sqlite3
from datetime import date, datetime

# ================= НАСТРОЙКИ =================
KDALICH_CSV = "lich_export.csv"
DB_PATH = "data/vacations.db"
BACKUP_PATH = f"data/vacations.db.bak_safe_{datetime.now().strftime('%Y%m%d_%H%M%S')}"
# =============================================

def find_otp_csv():
    for name in ("otp_export.csv", "kd_otp.csv"):
        if os.path.exists(name):
            return name
    matches = glob.glob("*otp*.csv")
    if matches:
        return matches[0]
    raise FileNotFoundError("Не найден CSV-файл с отпусками (*otp*.csv).")

def normalize_fio(fio: str) -> str:
    return " ".join(fio.lower().replace("ё", "е").split())

def parse_date(val: str):
    v = str(val or "").strip()[:10]
    if not v or v in ("0000-00-00", "1899-12-30"):
        return None
    for fmt in ("%Y-%m-%d", "%d.%m.%Y"):
        try:
            return datetime.strptime(v, fmt).date()
        except ValueError:
            pass
    return None

def to_int(val: str) -> int:
    s = str(val or "").strip()
    if not s:
        return 0
    try:
        return int(float(s.replace(",", ".")))
    except ValueError:
        return 0

def get_seniority_quota(years: int) -> int:
    if years >= 15: return 10
    if years >= 10: return 7
    if years >= 5:  return 5
    if years >= 1:  return 1
    return 0

def main():
    otp_csv = find_otp_csv()
    shutil.copy2(DB_PATH, BACKUP_PATH)
    print(f"[OK] Резервная копия БД: {BACKUP_PATH}")

    # 1. Связь VNUT_N -> ФИО из lich_export.csv
    vnut_by_fio = {}
    with open(KDALICH_CSV, mode="r", encoding="utf-8-sig") as f:
        for row in csv.DictReader(f, delimiter=";"):
            if row.get("DAT_UVOL", "").strip():
                continue
            fio = f"{row['FAM']} {row['IM']} {row['OTCH']}".strip()
            vnut_by_fio[normalize_fio(fio)] = row.get("VNUT_N", "").strip()

    # 2. Загружаем эталонный остаток выслуги из файла отпусков:
    # В старой программе DN_DOP = остаток выслуги ДО приказа, DN_VSDOP = использовано выслуги В приказе.
    # Остаток ПОСЛЕ приказа = max(0, DN_DOP - DN_VSDOP)
    otp_records = {}
    with open(otp_csv, mode="r", encoding="utf-8-sig") as f:
        for idx, row in enumerate(csv.DictReader(f, delimiter=";")):
            vnut = row.get("VNUT_N", "").strip()
            p_start = parse_date(row.get("DATA_NP"))
            if not vnut or not p_start:
                continue

            vid = row.get("VID_OTP", "").strip().lower()
            if vid and "ежегод" not in vid and "компенс" not in vid and "ненорм" not in vid:
                continue

            vcod = to_int(row.get("VCOD")) or idx
            dn_dop = to_int(row.get("DN_DOP"))
            dn_vsdop = to_int(row.get("DN_VSDOP"))
            rem_after = max(0, dn_dop - dn_vsdop)

            key = (vnut, p_start.isoformat())
            otp_records.setdefault(key, []).append((vcod, rem_after))

    target_ost_by_period = {}
    for key, entries in otp_records.items():
        entries.sort(key=lambda x: x[0])
        target_ost_by_period[key] = entries[-1][1]

    conn = sqlite3.connect(DB_PATH)
    conn.row_factory = sqlite3.Row
    cur = conn.cursor()

    holidays = {
        r["date"] for r in cur.execute("SELECT date FROM work_calendar_days WHERE day_type = 'holiday'")
    }

    def count_vac_days(d1_str: str, d2_str: str) -> int:
        d1, d2 = parse_date(d1_str), parse_date(d2_str)
        if not d1 or not d2 or d2 < d1:
            return 0
        total = (d2 - d1).days + 1
        cur_d = d1
        while cur_d <= d2:
            if cur_d.isoformat() in holidays:
                total -= 1
            cur_d = date.fromordinal(cur_d.toordinal() + 1)
        return max(0, total)

    cur.execute("SELECT id, last_name, first_name, middle_name, hired_at, experience FROM users")
    users = cur.fetchall()

    updated_rows = 0
    inserted_rows = 0

    for u in users:
        fio = f"{u['last_name']} {u['first_name']} {u['middle_name']}".strip()
        vnut = vnut_by_fio.get(normalize_fio(fio))
        if not vnut:
            continue

        hired = parse_date(u["hired_at"])
        exp_days = int(u["experience"] or 0)
        if not hired:
            continue

        cur.execute("SELECT start_date FROM work_years WHERE user_id = ? ORDER BY start_date", (u["id"],))
        wy_list = [r["start_date"][:10] for r in cur.fetchall()]

        for wy_start_str in wy_list:
            key = (vnut, wy_start_str)
            if key not in target_ost_by_period:
                continue

            target_ost = target_ost_by_period[key]
            wy_start = parse_date(wy_start_str)

            staj_days = exp_days + max(0, (wy_start - hired).days)
            quota = get_seniority_quota(staj_days // 365)

            cur.execute("""
                SELECT start_date, end_date FROM vacations
                WHERE user_id = ? AND work_year_start = ? AND kind = 'seniority'
                  AND status NOT IN ('cancelled', 'rejected')
            """, (u["id"], wy_start_str))
            used_in_vac = sum(count_vac_days(v["start_date"], v["end_date"]) for v in cur.fetchall())

            needed_opening = max(0, quota - used_in_vac - target_ost)

            cur.execute("""
                SELECT seniority FROM vacation_opening_usage
                WHERE user_id = ? AND work_year_start = ?
            """, (u["id"], wy_start_str))
            existing = cur.fetchone()

            if existing:
                old_val = existing["seniority"]
                # ЗАЩИТА: никогда не трогаем закрытые периоды с заглушкой >= 30
                if old_val >= 30:
                    continue
                if old_val != needed_opening:
                    cur.execute("""
                        UPDATE vacation_opening_usage SET seniority = ?
                        WHERE user_id = ? AND work_year_start = ?
                    """, (needed_opening, u["id"], wy_start_str))
                    updated_rows += 1
                    print(f"[UPD] {fio:<32} | Год {wy_start_str}: opening {old_val} -> {needed_opening} (ост. в DBF={target_ost})")
            else:
                if needed_opening > 0:
                    cur.execute("""
                        INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority)
                        VALUES (?, ?, 0, 0, ?)
                    """, (u["id"], wy_start_str, needed_opening))
                    inserted_rows += 1
                    print(f"[INS] {fio:<32} | Год {wy_start_str}: добавлен opening={needed_opening} (ост. в DBF={target_ost})")

    conn.commit()
    conn.close()
    print("-" * 95)
    print(f"Готово! Обновлено строк: {updated_rows}, добавлено: {inserted_rows}.")

if __name__ == "__main__":
    main()
