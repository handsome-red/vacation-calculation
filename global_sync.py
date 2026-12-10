import sqlite3
import csv
import io
from datetime import datetime, timedelta

db_path = 'data/vacations.db'
lich_path = '/mnt/share/lich_export.csv'
otp_path = '/mnt/share/otp_export.csv'

def load_csv(path):
    with open(path, 'rb') as f:
        raw = f.read().replace(bytes(1), b'')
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

def norm_date(s):
    s = (s or '').strip()
    for fmt in ('%Y-%m-%d', '%d.%m.%Y'):
        try:
            return datetime.strptime(s, fmt).strftime('%Y-%m-%d')
        except ValueError:
            pass
    return ''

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
max_vysl_by_vnut = {}
is_civil_by_vnut = {}
planned_vacations = set()

for o in otps:
    if (o.get('ISKL') or '').upper() == 'T':
        continue
    v = (o.get('VNUT_N') or '').strip()
    np = norm_date(o.get('DATA_NP'))
    dn = norm_date(o.get('DATA_N'))
    dk = norm_date(o.get('DATA_KF')) or norm_date(o.get('DATA_K'))
    vid = (o.get('VID_OTP') or '').lower()
    if not v:
        continue

    dn_osn = to_int(o.get('DN_OSN'))
    dn_dolj = to_int(o.get('DN_DOLJ'))
    dn_dop = to_int(o.get('DN_DOP'))
    vs = to_int(o.get('DN_VS'))
    vs_dolj = to_int(o.get('DN_VSDOLJ'))
    vs_dop = to_int(o.get('DN_VSDOP'))

    if dn_osn == 30 or dn_dolj > 0 or dn_dop > 0:
        is_civil_by_vnut[v] = True

    if np >= '2024-01-01':
        if dn_dop > max_vysl_by_vnut.get(v, 0):
            max_vysl_by_vnut[v] = dn_dop

    if dn and dk and 'ежегодн' in vid and vs == 0 and vs_dolj == 0 and vs_dop == 0:
        planned_vacations.add((v, dn, dk))

    if not np:
        continue

    vcod = (o.get('VCOD') or '').strip()
    rem_osn = max(0, dn_osn - vs)
    rem_nsd = max(0, dn_dolj - vs_dolj)
    rem_vysl = max(0, dn_dop - vs_dop)

    csv_periods.setdefault(v, {})
    if np not in csv_periods[v] or vcod >= csv_periods[v][np][0]:
        csv_periods[v][np] = (vcod, rem_osn, rem_nsd, rem_vysl)

conn = sqlite3.connect(db_path)
cur = conn.cursor()

cur.execute("SELECT date FROM work_calendar_days WHERE day_type = 'holiday'")
holidays = {r[0].strip() for r in cur.fetchall()}

def count_vac_days(d_from, d_to):
    dt1 = datetime.strptime(d_from, '%Y-%m-%d')
    dt2 = datetime.strptime(d_to, '%Y-%m-%d')
    if dt2 < dt1:
        return 0
    days = 0
    cur_d = dt1
    while cur_d <= dt2:
        if cur_d.strftime('%Y-%m-%d') not in holidays:
            days += 1
        cur_d += timedelta(days=1)
    return days

def trim_vacation_end(d_from, d_to, days_to_remove):
    dt1 = datetime.strptime(d_from, '%Y-%m-%d')
    dt2 = datetime.strptime(d_to, '%Y-%m-%d')
    removed = 0
    while removed < days_to_remove and dt2 >= dt1:
        if dt2.strftime('%Y-%m-%d') not in holidays:
            removed += 1
        dt2 -= timedelta(days=1)
    while dt2 >= dt1 and dt2.strftime('%Y-%m-%d') in holidays:
        dt2 -= timedelta(days=1)
    return dt2.strftime('%Y-%m-%d') if dt2 >= dt1 else None

cur.execute("SELECT id, last_name, first_name, middle_name, hired_at, experience FROM users")
users = cur.fetchall()
today_dt = datetime(2026, 12, 9)

exp_fixed = 0
for uid, ln, fn, mn, hired_at, exp_days in users:
    fio = norm_fio(ln, fn, mn)
    vnuts = fio_to_vnuts.get(fio, [])
    if not vnuts:
        continue

    target_vysl = max((max_vysl_by_vnut.get(v, 0) for v in vnuts), default=0)
    dt_hired = datetime.strptime(hired_at, '%Y-%m-%d')
    worked_days = max(0, (today_dt - dt_hired).days)

    cur_years = int((exp_days + worked_days) // 365.25)
    cur_vysl = seniority_for_years(cur_years)

    if target_vysl == 0 and exp_days > 0:
        cur.execute("UPDATE users SET experience = 0 WHERE id = ?", (uid,))
        exp_fixed += 1
    elif target_vysl == 10 and cur_vysl < 10:
        needed_exp = max(exp_days, int(15.5 * 365.25) - worked_days)
        cur.execute("UPDATE users SET experience = ? WHERE id = ?", (needed_exp, uid))
        exp_fixed += 1
    elif target_vysl == 7 and cur_vysl < 7:
        needed_exp = max(exp_days, int(10.5 * 365.25) - worked_days)
        cur.execute("UPDATE users SET experience = ? WHERE id = ?", (needed_exp, uid))
        exp_fixed += 1
    elif target_vysl == 5 and cur_vysl < 5:
        needed_exp = max(exp_days, int(5.5 * 365.25) - worked_days)
        cur.execute("UPDATE users SET experience = ? WHERE id = ?", (needed_exp, uid))
        exp_fixed += 1

cur.execute("DELETE FROM vacation_opening_usage")
cur.execute("SELECT id, last_name, first_name, middle_name, hired_at, experience FROM users")
users = cur.fetchall()

drafted_count = 0
trimmed_count = 0
opening_count = 0

for uid, ln, fn, mn, hired_at, exp_days in users:
    fio = norm_fio(ln, fn, mn)
    vnuts = fio_to_vnuts.get(fio, [])
    if not vnuts:
        continue

    for v in vnuts:
        for (_, dn, dk) in [p for p in planned_vacations if p[0] == v]:
            cur.execute("UPDATE vacations SET status = 'DRAFT' WHERE user_id = ? AND start_date = ? AND end_date = ? AND status = 'APPROVED'", (uid, dn, dk))
            drafted_count += cur.rowcount

    is_civil = any(is_civil_by_vnut.get(v, False) for v in vnuts)
    base_limit = 30 if is_civil else 28
    irr_limit = 3 if is_civil else 0

    emp_csv = []
    for v in vnuts:
        for np, (_, ro, rn, rv) in csv_periods.get(v, {}).items():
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

        if first_csv_dt and dt_wy_e < first_csv_dt and idx < len(wys) - 1:
            cur.execute("INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority) VALUES (?, ?, 60, 30, 30)", (uid, wy_s))
            opening_count += 1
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

        limits = {'base': base_limit, 'irregular': irr_limit, 'seniority': sen_limit}
        targets = {'base': t_osn, 'irregular': t_nsd, 'seniority': t_vysl}

        for kind in ('base', 'irregular', 'seniority'):
            cur.execute("SELECT id, start_date, end_date FROM vacations WHERE user_id = ? AND work_year_start = ? AND kind = ? AND status = 'APPROVED' ORDER BY start_date DESC", (uid, wy_s, kind))
            v_rows = cur.fetchall()
            used_days = sum(count_vac_days(sd, ed) for _, sd, ed in v_rows)
            max_allowed = max(0, limits[kind] - targets[kind])

            if used_days > max_allowed and v_rows:
                excess = used_days - max_allowed
                for vid, sd, ed in v_rows:
                    if excess <= 0:
                        break
                    cur_len = count_vac_days(sd, ed)
                    if cur_len <= excess:
                        cur.execute("DELETE FROM vacations WHERE id = ?", (vid,))
                        excess -= cur_len
                        trimmed_count += 1
                    else:
                        new_ed = trim_vacation_end(sd, ed, excess)
                        if new_ed:
                            cur.execute("UPDATE vacations SET end_date = ? WHERE id = ?", (new_ed, vid))
                        else:
                            cur.execute("DELETE FROM vacations WHERE id = ?", (vid,))
                        excess = 0
                        trimmed_count += 1

        cur.execute("SELECT kind, start_date, end_date FROM vacations WHERE user_id = ? AND work_year_start = ? AND status = 'APPROVED'", (uid, wy_s))
        used = {'base': 0, 'irregular': 0, 'seniority': 0}
        for k, sd, ed in cur.fetchall():
            if k in used:
                used[k] += count_vac_days(sd, ed)

        op_b = max(0, (base_limit - used['base']) - t_osn)
        op_i = max(0, (irr_limit - used['irregular']) - t_nsd)
        op_s = max(0, (sen_limit - used['seniority']) - t_vysl)

        if t_osn == 0 and idx < len(wys) - 1:
            op_b = max(op_b, 60)
        if t_nsd == 0 and idx < len(wys) - 1:
            op_i = max(op_i, 30)
        if t_vysl == 0 and idx < len(wys) - 1:
            op_s = max(op_s, 30)

        if op_b > 0 or op_i > 0 or op_s > 0:
            cur.execute("INSERT INTO vacation_opening_usage (user_id, work_year_start, base, irregular, seniority) VALUES (?, ?, ?, ?, ?)", (uid, wy_s, op_b, op_i, op_s))
            opening_count += 1

conn.commit()
conn.close()
print(f"Готово! Стаж выслуги: {exp_fixed} | План в DRAFT: {drafted_count} | Уточнено дат: {trimmed_count} | Записей opening_usage: {opening_count}")