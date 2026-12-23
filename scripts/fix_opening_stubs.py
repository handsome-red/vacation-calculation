import argparse
import shutil
import sqlite3
from datetime import date, datetime

DB_PATH = "data/vacations.db"
# Заглушка, которую массово вставляли старые скрипты синхронизации
# (fix_all_balances.py / global_sync.py / master_sync.py / sync_exact_388.py):
# "INSERT INTO vacation_opening_usage ... VALUES (?, ?, 60, 30, 30)"
STUB = (60, 30, 30)

# Должности прочего персонала (не госслужащие) — mirror user.Position.IsCivilServant
NON_CIVIL_POSITIONS = {
    "garage_manager", "driver", "watchman", "facility_manager",
    "warehouse_manager", "document_clerk", "record_clerk", "handyman",
    "software_engineer", "",
}
# Должности с ненормированным служебным днём — mirror user.Position.isIrregular
IRREGULAR_POSITIONS = {
    "director", "head_of_territorial_department", "deputy_director",
    "head_of_department", "lead_specialist_expert", "chief_specialist_expert",
    "specialist_expert", "assistant", "deputy_head", "lead_specialist",
}
BASE_ANNUAL_DAYS = 30  # vacation.BaseAnnualDays
IRREGULAR_DAYS = 3     # vacation.IrregularDays


def parse_date(val):
    v = str(val or "").strip()[:10]
    try:
        return datetime.strptime(v, "%Y-%m-%d").date()
    except ValueError:
        return None


def normalize_fio(fio):
    return " ".join(fio.lower().replace("ё", "е").split())


def full_years(start, at):
    if start is None or at < start:
        return 0
    years = at.year - start.year
    if (at.month, at.day) < (start.month, start.day):
        years -= 1
    return max(0, years)


def seniority_days(civil, eff_start, at):
    """Выслуга лет на начало рабочего года — mirror seniorityForExperience."""
    if not civil:
        return 0
    years = full_years(eff_start, at)
    if years < 1:
        return 0
    if years < 5:
        return 1
    if years < 10:
        return 5
    if years < 15:
        return 7
    return 10


def year_norms(position, eff_start, year_start):
    """Годовая норма по видам: (base, irregular, seniority)."""
    civil = position not in NON_CIVIL_POSITIONS
    irregular = IRREGULAR_DAYS if position in IRREGULAR_POSITIONS else 0
    return BASE_ANNUAL_DAYS, irregular, seniority_days(civil, eff_start, year_start)


def main():
    ap = argparse.ArgumentParser(
        description="Чистит заглушки 60/30/30 в vacation_opening_usage, из-за которых "
                    "«списано» за прошлые годы превышает норму.")
    ap.add_argument("--db", default=DB_PATH)
    ap.add_argument("--mode", choices=["close", "delete"], default="close",
                    help="close: год остаётся закрытым, opening = норма − оформленные отпуска; "
                         "delete: заглушка удаляется, если по году есть оформленные отпуска")
    ap.add_argument("--apply", action="store_true",
                    help="записать изменения (по умолчанию — только отчёт)")
    ap.add_argument("--user", default=None,
                    help="обработать только одного сотрудника (id или фамилия)")
    args = ap.parse_args()

    if args.apply:
        backup = f"{args.db}.bak_stubs_{datetime.now().strftime('%Y%m%d_%H%M%S')}"
        shutil.copy2(args.db, backup)
        print(f"[OK] Резервная копия БД: {backup}")

    conn = sqlite3.connect(args.db)
    conn.row_factory = sqlite3.Row
    cur = conn.cursor()

    holidays = {r["date"] for r in cur.execute(
        "SELECT date FROM work_calendar_days WHERE day_type = 'holiday'")}

    def chargeable(start, end):
        d1, d2 = parse_date(start), parse_date(end)
        if not d1 or not d2 or d2 < d1:
            return 0
        n, d = 0, d1
        while d <= d2:
            if d.isoformat() not in holidays:
                n += 1
            d = date.fromordinal(d.toordinal() + 1)
        return n

    rows = cur.execute("""
        SELECT o.user_id, o.work_year_start, o.base, o.irregular, o.seniority,
               u.last_name, u.first_name, u.middle_name, u.position, u.hired_at, u.experience
        FROM vacation_opening_usage o
        JOIN users u ON u.id = o.user_id
        WHERE o.base = ? AND o.irregular = ? AND o.seniority = ?
        ORDER BY u.last_name, o.work_year_start
    """, STUB).fetchall()
    if args.user:
        key = normalize_fio(args.user)
        rows = [r for r in rows
                if r["user_id"] == args.user
                or key in normalize_fio(f"{r['last_name']} {r['first_name']} {r['middle_name']}")]

    deleted = updated = 0
    for r in rows:
        wy_start = parse_date(r["work_year_start"])
        hired = parse_date(r["hired_at"])
        exp_days = int(r["experience"] or 0)
        eff_start = hired
        if hired and exp_days:
            eff_start = date.fromordinal(hired.toordinal() - exp_days)

        norm_base, norm_irr, norm_sen = year_norms(r["position"], eff_start, wy_start)

        used = {"base": 0, "irregular": 0, "seniority": 0}
        for v in cur.execute("""
                SELECT kind, start_date, end_date FROM vacations
                WHERE user_id = ? AND work_year_start = ?
                  AND status NOT IN ('CANCELLED', 'REJECTED')
            """, (r["user_id"], r["work_year_start"])):
            if v["kind"] in used:
                used[v["kind"]] += chargeable(v["start_date"], v["end_date"])

        has_vacations = any(used.values())
        fio = f"{r['last_name']} {r['first_name']} {r['middle_name']}".strip()

        if has_vacations and args.mode == "delete":
            print(f"[DEL] {fio:<40} | год {r['work_year_start']}: заглушка удалена "
                  f"(оформлено осн. {used['base']}, ненорм. {used['irregular']}, выслуга {used['seniority']} дн.)")
            if args.apply:
                cur.execute("DELETE FROM vacation_opening_usage WHERE user_id = ? AND work_year_start = ?",
                            (r["user_id"], r["work_year_start"]))
            deleted += 1
            continue

        if has_vacations:
            # Год остаётся закрытым, но без двойного счёта: opening = норма − оформленные отпуска.
            new_base = max(0, norm_base - used["base"])
            new_irr = max(0, norm_irr - used["irregular"])
            new_sen = max(0, norm_sen - used["seniority"])
        else:
            # Отпусков нет — заглушка закрывает год; выравниваем до реальной нормы,
            # чтобы «списано» не выглядело больше «положено».
            new_base, new_irr, new_sen = norm_base, norm_irr, norm_sen

        if (new_base, new_irr, new_sen) in [(r["base"], r["irregular"], r["seniority"]), (0, 0, 0)]:
            action = "без изменений"
            if (new_base, new_irr, new_sen) == (0, 0, 0):
                action = "строка удалена (opening станет 0/0/0)"
                if args.apply:
                    cur.execute("DELETE FROM vacation_opening_usage WHERE user_id = ? AND work_year_start = ?",
                                (r["user_id"], r["work_year_start"]))
                deleted += 1
            if action == "без изменений":
                continue
            print(f"[DEL] {fio:<40} | год {r['work_year_start']}: {action}")
            continue

        print(f"[UPD] {fio:<40} | год {r['work_year_start']}: opening "
              f"{r['base']}/{r['irregular']}/{r['seniority']} -> {new_base}/{new_irr}/{new_sen} "
              f"(норма {norm_base}/{norm_irr}/{norm_sen}, оформлено "
              f"{used['base']}/{used['irregular']}/{used['seniority']})")
        if args.apply:
            cur.execute("""
                UPDATE vacation_opening_usage
                SET base = ?, irregular = ?, seniority = ?
                WHERE user_id = ? AND work_year_start = ?
            """, (new_base, new_irr, new_sen, r["user_id"], r["work_year_start"]))
        updated += 1

    if args.apply:
        conn.commit()
    conn.close()

    print("-" * 100)
    print(f"Строк к удалению: {deleted}, к обновлению: {updated}. "
          f"{'Изменения применены.' if args.apply else 'Режим отчёта: для записи добавьте --apply.'}")


if __name__ == "__main__":
    main()

