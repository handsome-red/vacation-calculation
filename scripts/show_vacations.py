import csv, io
from collections import defaultdict

def load_csv(path):
    with open(path, "rb") as f:
        raw = f.read().replace(b"\x00", b"")
    text = raw.decode("utf-8-sig", errors="replace")
    return list(csv.DictReader(io.StringIO(text), delimiter=";"))

employees = {}
for r in load_csv("./csv/lich_export.csv"):
    vid = (r.get("VNUT_N") or "").strip()
    if vid:
        fio = " ".join(filter(None, [
            (r.get("FAM") or "").strip(),
            (r.get("IM") or "").strip(),
            (r.get("OTCH") or "").strip()
        ]))
        employees[vid] = fio or ("Сотрудник (VNUT_N: " + vid + ")")

otp_by_emp = defaultdict(list)
for r in load_csv("./csv/otp_export.csv"):
    vid = (r.get("VNUT_N") or "").strip()
    if vid:
        otp_by_emp[vid].append(r)

sorted_ids = sorted(otp_by_emp.keys(), key=lambda x: (employees.get(x, "ЯЯЯ"), x))

for vid in sorted_ids:
    fio = employees.get(vid, "Сотрудник (VNUT_N: " + vid + ")")
    print("=== " + fio + " (VNUT_N: " + vid + ") ===")
    
    recs = sorted(
        otp_by_emp[vid],
        key=lambda x: (
            x.get("DATA_NP") or "9999-99-99",
            x.get("DATA_N") or "9999-99-99",
            x.get("DATAPRIK") or ""
        )
    )
    
    for r in recs:
        rg = (r.get("DATA_NP") or "---") + " .. " + (r.get("DATA_KP") or "---")
        dates = (r.get("DATA_N") or "---") + " .. " + (r.get("DATA_K") or "---")
        vid_otp = (r.get("VID_OTP") or "").ljust(22)
        prik = (r.get("NPRIK") or "").ljust(8)
        osn = "осн:" + (r.get("DN_OSN") or "0") + "(-" + (r.get("DN_VS") or "0") + ")"
        dop = "высл:" + (r.get("DN_DOP") or "0") + "(-" + (r.get("DN_VSDOP") or "0") + ")"
        nsd = "нсд:" + (r.get("DN_DOLJ") or "0") + "(-" + (r.get("DN_VSDOLJ") or "0") + ")"
        print("  РГ:", rg, "| Отпуск:", dates, "|", vid_otp, "| Пр:", prik, "|", osn, "|", dop, "|", nsd)
    print()
