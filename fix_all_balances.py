import sqlite3
import csv
import io
from datetime import datetime

db_path = 'data/vacations.db'
lich_path = '/mnt/share/lich_export.csv'
otp_path = '/mnt/share/otp_export.csv'

def load_csv(path):
    with open(path, 'rb') as f:
        raw = f.read().replace(b'\x00', b'')
    text = raw.decode('utf-8-sig', errors='replace')
    reader = csv.DictReader(io.StringIO(text), delimiter=';')
    return [
        {(k.strip().lstrip('\ufeff') if k else ''): (v.strip() if v else '') for k, v in r.items()}
        for r in reader
    ]

def norm_fio(l, f, m):
    c = lambda s: (s or '').strip().lower().replace('ё', 'е')
    return f"{c(l)} {c(f)} {c(m)}".strip()

def to_int(v):
    try:
        return int(float((v or '').replace(',', '.'))) if v else 0
    except ValueError:
        return 0

def seniority_for_years(years):
    if years < 5: return 1
    elif years < 10: return 5
    elif years < 15: return 7
    return 10

emps = load_csv(lich_path)
otps = load_csv(otp_path)

fio_to_vnuts = {}
for e in emps:
    v = (e.get('VNUT_N') or '').strip()
    if v:
        fio_to_vnuts.setdefault(norm_fio(e.get('FAM'), e.get('IM'), e.get('OTCH')), []).append(v)

csv_periods = {}
is_civil_by_vnut = {}

for o in otps:
    if (o.get('ISKL') or '').upper() == 'T':
        continue
    v = (o.get('VNUT_N') or '').strip()
    np = (o.get('DATA_NP') or '').strip()
    if not v or not np:
        continue

    dn_osn = to_int(o.get('DN_OSN'))
    dn_dolj = to_int(o.get('DN_DOLJ'))
    dn_dop = to_int(o.get('DN_DOP'))
    if dn_osn == 30 or dn_dolj > 0 or dn_dop > 0:
        is_civil_by_vnut[v] = True

    vcod = (o.get('VCOD') or '').strip()
    rem_osn = max(0, dn_osn - to_int(o.get('DN_VS')))
    rem_nsd = max(0, dn_dolj - to_int(o.get('DN_VSDOLJ')))
    rem_vysl = max(0, dn_dop - to_int(o.get('DN_VSDOP')))

    csv_periods.setdefault(v, {})
    if np not in csv_periods[v] or vcod >= csv_periods[v][np][0]:
        csv_periods[v][np] = (vcod, rem_osn, rem_nsd, rem_vysl, o.get('DATA_KP', ''))

conn = sqlite3.connect(db_path)
cur = conn.cursor()

cur.execute("SELECT date FROM work_calendar_days WHERE day_type = 'holiday'")
holidays = {r[0].strip() for r in cur.fetchall()}

def count_vac_days(d_from, d_to):
    dt1 = datetime.strptime(d_from, '%Y-%m-%d')
    dt2 = datetime.strptime(d_to, '%Y-%m-%d')
    days = 0
    cur_d = dt1
    while cur_d <= dt2:
        if cur_d.strftime('%Y-%m-%d') not in holidays:
            days += 1
        cur_d = datetime.fromordinal(cur_d.toordinal() + 1)
    return days

cur.execute("DELETE FROM vacation_opening_usage")
cur.execute("SELECT id, last_name, first_name, middle_name, hired_at, experience FROM users")
users = cur.fetchall()

for uid, ln, fn, mn, hired_at, exp_days in users:
    fio = norm_fio(ln, fn, mn)
    vnuts = fio_to_vnuts.get(fio, [])
    if not vnuts:
        continue

    is_civil = any(is_civil_by_vnut.get(v, False) for v in vnuts)
    base_limit = 30 if is_civil else 28
    irr_limit = 3 if is_civil else 0

    emp_csv = []
    for v in vnuts:
        for np, (_, ro, rn, rv, kp) in csv_periods.get(v, {}).items():
            try:
                emp_csv.append((datetime.strptime(np, '%Y-%m-%d'), ro, rn, rv))
            except ValueError:
                pass
    emp_csv.sort(key=lambda x: x[0])

    cur.execute("SELECT start_date, end_date FROM work_years WHERE user_id = ? ORDER BY start_date", (uid,))
    wys = cur.fetchall()
    dt_hired = datetime.strptime(hired_at, '%Y-%m-%d')
    first_csv_dt = emp_csv[0][0] if emp_csv else None

    for idx, (wy_s, wy_e) in enumerate(wys):
        dt_wy_s = datetime.strptime(wy_s, '%Y-%m-%d')
        dt_wy_e = datetime.strptime(wy_e, '%Y-%m-%d')

        # Архивные годы до начала истории в CSV закрываем полностью
        if first_csv_dt and dt_wy_e < first_csv_dt and idx < len(wys) - 1:
            cur.execute("INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority) VALUES (?, ?, 60, 30, 30)", (uid, wy_s))
            continue

        matched = None
        if emp_csv:
            best = min(emp_csv, key=lambda c: abs((dt_wy_s - c[0]).days))
            if abs((dt_wy_s - best[0]).days) <= 260:
                matched = best

        if not matched:
            continue

        _, t_osn, t_nsd, t_vysl = matched

        total_exp_days = exp_days + max(0, (dt_wy_s - dt_hired).days)
        exp_years = int(total_exp_days // 365.25)
        sen_limit = seniority_for_years(exp_years) if is_civil else 0

        cur.execute("SELECT kind, start_date, end_date FROM vacations WHERE user_id = ? AND work_year_start = ? AND status = 'APPROVED'", (uid, wy_s))
        used = {'base': 0, 'irregular': 0, 'seniority': 0}
        for k, sd, ed in cur.fetchall():
            if k in used:
                used[k] += count_vac_days(sd, ed)

        # Точная компенсация разницы между тем, что даёт БД, и эталонным остатком из CSV
        op_b = max(0, (base_limit - used['base']) - t_osn)
        op_i = max(0, (irr_limit - used['irregular']) - t_nsd)
        op_s = max(0, (sen_limit - used['seniority']) - t_vysl)

        # Если по CSV остаток 0, а год уже прошёл, гарантируем обнуление с запасом
        if t_osn == 0 and idx < len(wys) - 1: op_b = max(op_b, 60)
        if t_nsd == 0 and idx < len(wys) - 1: op_i = max(op_i, 30)
        if t_vysl == 0 and idx < len(wys) - 1: op_s = max(op_s, 30)

        if op_b > 0 or op_i > 0 or op_s > 0:
            cur.execute("""
                INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority)
                VALUES (?, ?, ?, ?, ?)
            """, (uid, wy_s, op_b, op_i, op_s))

conn.commit()
conn.close()
print("Выравнивание завершено! Запускаем повторный аудит...\n")
