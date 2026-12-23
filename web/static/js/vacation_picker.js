(function () {
    const el = document.getElementById("calendar");
    if (!el) return;

    const userId = el.dataset.userId;
    // Администратор может выбрать прошедшие даты (правило обходится с предупреждением).
    const isAdmin = el.dataset.isAdmin === "true";
    const today = isoToday();

    const MONTHS = ["Январь", "Февраль", "Март", "Апрель", "Май", "Июнь",
        "Июль", "Август", "Сентябрь", "Октябрь", "Ноябрь", "Декабрь"];
    const WEEKDAYS = ["Пн", "Вт", "Ср", "Чт", "Пт", "Сб", "Вс"];
    const MONTHS_GENITIVE = ["января", "февраля", "марта", "апреля", "мая", "июня",
        "июля", "августа", "сентября", "октября", "ноября", "декабря"];

    // Сообщение об ошибке на странице (ui.js); без него — обычный alert.
    const notify = (message) => (window.UI ? window.UI.notify(message) : alert(message));

    const state = {
        year: parseInt(el.dataset.year, 10) || new Date().getFullYear(), // показываемый год
        years: new Map(),         // год -> Promise ответа сервера { year, days } (кэш загрузки)
        loaded: new Map(),        // год -> ответ сервера (уже загруженные)
        dayByDate: new Map(),     // "2026-10-01" -> { date, isWeekend, isHoliday, ... } по всем загруженным годам
        busyDates: new Set(),     // "2026-10-01" — дни, занятые другими отпусками
        periods: [],              // [{ from, to, kind, kindLabel }, ...] — могут переходить через год
        pendingStart: null,       // "2026-10-01" — первый клик; второй можно сделать в другом году
        // Сколько дней выбранного вида можно взять с даты start (считает сервер):
        // { start, kind, promise, value: { days, lastDay, unlimited } | null, error }
        limit: null,
        // год -> AbortController незавершённого запроса календаря этого года
        loadAbort: new Map(),
    };

    // Переключатель года — над сеткой месяцев.
    const nav = document.createElement("div");
    nav.className = "picker-nav";
    el.before(nav);

    showYear(state.year);

    // Валидный год календаря: ровно 4 цифры и разумный диапазон. Отсекает
    // запросы при посимвольном наборе года в поле даты (2 -> 20 -> 202 -> 2028).
    function isValidCalendarYear(year) {
        return /^\d{4}$/.test(String(year)) && year >= 2000 && year <= 2100;
    }

    // Загружает календарь года. Невалидный год — запрос не отправляется.
    // Повторный запрос того же года отменяет предыдущий незавершённый
    // (AbortController): «старый» промис перенаправляется на актуальный ответ,
    // поэтому гонки и непогашенные отмены не всплывают наружу.
    function loadYear(year) {
        if (!isValidCalendarYear(year)) {
            return Promise.reject(new Error(`некорректный год календаря: ${year}`));
        }
        if (state.years.has(year)) {
            return state.years.get(year);
        }

        state.loadAbort.get(year)?.abort();
        const controller = new AbortController();
        state.loadAbort.set(year, controller);

        const p = fetch(`/vacations/api/v1/users/${userId}/calendar?year=${year}`, {
            headers: { Accept: "application/json" },
            signal: controller.signal,
        })
            .then((res) => {
                if (!res.ok) throw new Error(`HTTP ${res.status}`);
                return res.json();
            })
            .then((data) => {
                for (const d of data.days) {
                    state.dayByDate.set(d.date, d);
                    if (d.events && d.events.length > 0) {
                        state.busyDates.add(d.date);
                    }
                }
                state.loaded.set(year, data);
                if (state.loadAbort.get(year) === controller) state.loadAbort.delete(year);
                return data;
            })
            .catch((err) => {
                if (controller.signal.aborted) {
                    // Запрос заменён новым для этого же года: ждём его результат.
                    const fresh = state.years.get(year);
                    if (fresh && fresh !== p) return fresh;
                }
                state.years.delete(year); // дать повторить попытку
                if (state.loadAbort.get(year) === controller) state.loadAbort.delete(year);
                throw err;
            });
        state.years.set(year, p);
        return p;
    }

    // Загружает все годы, через которые проходит период [from, to].
    function ensureYears(from, to) {
        const loads = [];
        for (let y = parseInt(from.slice(0, 4), 10); y <= parseInt(to.slice(0, 4), 10); y++) {
            if (!isValidCalendarYear(y)) {
                return Promise.reject(new Error(`некорректный год календаря: ${y}`));
            }
            loads.push(loadYear(y));
        }
        return Promise.all(loads);
    }

    async function showYear(year) {
        state.year = year;
        if (!state.loaded.has(year)) {
            renderNav();
            el.innerHTML = '<p class="muted">Загрузка…</p>';
        }
        try {
            await loadYear(year);
        } catch (err) {
            console.error("calendar load failed:", err);
            el.innerHTML = `<p class="error">Не удалось загрузить календарь: ${err.message}</p>`;
            return;
        }
        if (state.year === year) render();
    }

    function render() {
        // Сетка перерисовывается целиком: фокус клавиатуры возвращается на тот же день.
        const focusedDate = el.contains(document.activeElement) ? document.activeElement.dataset.date : null;
        renderNav();
        el.innerHTML = "";
        const data = state.loaded.get(state.year);
        if (!data) return;

        const byMonth = groupByMonth(data.days);

        for (let m = 1; m <= 12; m++) {
            const monthDays = byMonth.get(m) || [];
            if (monthDays.length === 0) continue;

            el.appendChild(renderMonth(data.year, m, monthDays));
        }

        renderPeriods();
        if (focusedDate) {
            const day = el.querySelector(`.day[data-date="${focusedDate}"][tabindex]`);
            if (day) day.focus();
        }
    }

    function renderNav() {
        nav.innerHTML = "";

        const prev = document.createElement("button");
        prev.type = "button";
        prev.textContent = `← ${state.year - 1}`;
        prev.addEventListener("click", () => showYear(state.year - 1));

        const label = document.createElement("strong");
        label.className = "picker-nav__year";
        label.textContent = String(state.year);

        const next = document.createElement("button");
        next.type = "button";
        next.textContent = `${state.year + 1} →`;
        next.addEventListener("click", () => showYear(state.year + 1));

        nav.append(prev, label, next);

        if (state.pendingStart) {
            const hint = document.createElement("span");
            hint.className = "picker-nav__hint";
            hint.textContent = `Начало: ${formatDate(state.pendingStart)} — ${limitHint()}`;
            nav.append(hint);
        }
    }

    function limitHint() {
        const limit = state.limit;
        if (!limit || limit.start !== state.pendingStart) return "выберите дату окончания (можно в другом году)";
        if (limit.error) return `не удалось посчитать доступные дни: ${limit.error}`;
        if (!limit.value) return "считаем доступные дни…";
        if (limit.value.unlimited) return "выберите дату окончания (можно в другом году)";
        if (!limit.value.lastDay) return `с этой даты нет доступных дней вида «${selectedKind().label}» — выберите другой вид или дату`;
        return `вида «${selectedKind().label}» доступно ${limit.value.days} дн., окончание не позже ${formatDate(limit.value.lastDay)}`;
    }

    // Запрашивает у сервера, сколько дней выбранного вида можно взять с даты start
    // вместе с уже выбранными периодами. Ответ кэшируется до смены начала или вида.
    function loadLimit(start) {
        const kind = selectedKind().value;
        if (state.limit && state.limit.start === start && state.limit.kind === kind) {
            return state.limit.promise;
        }
        const limit = { start, kind, value: null, error: null };
        limit.promise = fetch(`/vacations/api/v1/users/${userId}/vacations/limit`, {
            method: "POST",
            headers: { "Content-Type": "application/json", Accept: "application/json" },
            body: JSON.stringify({
                userId,
                kind,
                start,
                periods: state.periods.map((p) => ({ kind: p.kind, startDate: p.from, endDate: p.to })),
            }),
        })
            .then(async (res) => {
                const body = await res.json();
                if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`);
                limit.value = body;
                return body;
            })
            .catch((err) => {
                limit.error = err.message;
                throw err;
            })
            .finally(() => {
                if (state.limit === limit) render();
            });
        state.limit = limit;
        return limit.promise;
    }

    // День за пределами доступных дней вида: окончание на нём не уложится в остаток.
    function isOverLimit(date) {
        const limit = state.limit;
        if (!state.pendingStart || !limit || limit.start !== state.pendingStart || !limit.value) return false;
        if (limit.value.unlimited || date <= state.pendingStart) return false;
        return !limit.value.lastDay || date > limit.value.lastDay;
    }

    function renderMonth(year, monthNumber, days) {
        const month = document.createElement("div");
        month.className = "month";

        const h3 = document.createElement("h3");
        h3.textContent = MONTHS[monthNumber - 1];
        month.appendChild(h3);

        // шапка Пн..Вс
        const wdRow = document.createElement("div");
        wdRow.className = "weekdays";
        for (const w of WEEKDAYS) {
            const c = document.createElement("div");
            c.className = "weekday";
            c.textContent = w;
            wdRow.appendChild(c);
        }
        month.appendChild(wdRow);

        const daysEl = document.createElement("div");
        daysEl.className = "days";

        // offset до 1-го числа (неделя с понедельника)
        const firstWeekday = new Date(year, monthNumber - 1, 1).getDay();
        const offset = (firstWeekday + 6) % 7;
        for (let k = 0; k < offset; k++) {
            const empty = document.createElement("div");
            empty.className = "day empty";
            daysEl.appendChild(empty);
        }

        for (const d of days) {
            daysEl.appendChild(renderDay(d));
        }

        month.appendChild(daysEl);
        return month;
    }

    function renderDay(d) {
        const day = document.createElement("div");
        day.className = "day";
        day.dataset.date = d.date;
        day.textContent = d.day ?? parseInt(d.date.slice(8, 10), 10);

        if (d.isWeekend) day.classList.add("weekend");
        if (d.isHoliday) {
            day.classList.add("holiday");
            if (d.holidayName) day.title = d.holidayName;
        }

        const busy = state.busyDates.has(d.date);
        if (busy) day.classList.add("busy");
        const past = d.date < today;
        if (past) day.classList.add("past");

        if (isInSelected(d.date)) {
            day.classList.add("selected");
        }
        if (state.pendingStart === d.date) day.classList.add("pending");
        const overLimit = isOverLimit(d.date);
        if (overLimit) day.classList.add("over-limit");

        // Отпуск исчисляется в календарных днях: выходные и праздники выбирать можно,
        // нельзя дни, занятые другим отпуском, прошедшие (кроме администратора)
        // и окончание сверх доступных дней выбранного вида.
        const selectable = isSelectable(d.date) && !overLimit;
        day.setAttribute("aria-label", dayLabel(d, { busy, past, overLimit }));
        if (selectable) {
            // Выбор с клавиатуры: Tab до дня, Enter или пробел.
            day.setAttribute("role", "button");
            day.tabIndex = 0;
            day.setAttribute("aria-pressed", String(isInSelected(d.date) || state.pendingStart === d.date));
            day.addEventListener("click", () => onDayClick(d.date));
            day.addEventListener("keydown", (e) => {
                if (e.key !== "Enter" && e.key !== " ") return;
                e.preventDefault();
                onDayClick(d.date);
            });
        } else {
            day.setAttribute("aria-disabled", "true");
        }

        return day;
    }

    // Описание дня для скринридера: «3 июня 2030, суббота, выходной, занят другим отпуском».
    function dayLabel(d, flags) {
        const [y, m, dd] = d.date.split("-").map((s) => parseInt(s, 10));
        const parts = [`${dd} ${MONTHS_GENITIVE[m - 1]} ${y}`];
        if (d.isHoliday) parts.push(d.holidayName ? `праздник: ${d.holidayName}` : "праздник");
        else if (d.isWeekend) parts.push("выходной");
        if (flags.busy) parts.push("занят другим отпуском");
        if (state.pendingStart === d.date) parts.push("выбрано начало");
        else if (isInSelected(d.date)) parts.push("выбран");
        if (flags.past && !isAdmin) parts.push("прошедшая дата");
        if (flags.overLimit) parts.push("сверх доступных дней");
        return parts.join(", ");
    }

    function isInSelected(date) {
        return state.periods.some((p) => date >= p.from && date <= p.to);
    }

    async function onDayClick(date) {
        if (!isSelectable(date)) return;

        if (!state.pendingStart) {
            state.pendingStart = date;
            render();
            loadLimit(date).catch(() => { }); // ошибка показывается в подсказке
            return;
        }

        // Повторный клик по начальной дате отменяет начатый выбор.
        if (date === state.pendingStart) {
            state.pendingStart = null;
            render();
            return;
        }

        const [from, to] = date < state.pendingStart
            ? [date, state.pendingStart]
            : [state.pendingStart, date];

        // Больше доступных дней выбранного вида взять нельзя (при выборе назад
        // начало другое — остаток считается от него).
        const kind = selectedKind();
        let limit;
        try {
            limit = await loadLimit(from);
        } catch (err) {
            notify("Не удалось посчитать доступные дни: " + err.message);
            return;
        }
        if (!limit.unlimited && (!limit.lastDay || to > limit.lastDay)) {
            notify(limit.days > 0
                ? `Вида «${kind.label}» доступно ${limit.days} дн.: с ${formatDate(from)} отпуск можно закончить не позже ${formatDate(limit.lastDay)}`
                : `С ${formatDate(from)} нет доступных дней вида «${kind.label}». Выберите другой вид или другие даты`);
            if (from !== state.pendingStart) loadLimit(state.pendingStart).catch(() => { });
            render();
            return;
        }

        // Период может идти через несколько лет: нужны праздники и занятые дни каждого.
        try {
            await ensureYears(from, to);
        } catch (err) {
            notify("Не удалось загрузить календарь: " + err.message);
            return;
        }

        // блокируем только занятые дни (чужие отпуска).
        const busy = datesBetween(from, to).find((iso) => state.busyDates.has(iso));
        if (busy) {
            notify(`День ${formatDate(busy)} занят другим отпуском`);
            state.pendingStart = null;
            render();
            return;
        }

        // не должно пересекаться с уже выбранными в текущей заявке
        if (state.periods.some((p) => overlaps(p, { from, to }))) {
            notify("Период пересекается с уже выбранным");
            state.pendingStart = null;
            render();
            return;
        }

        state.periods.push({ from, to, kind: kind.value, kindLabel: kind.label });
        state.pendingStart = null;
        state.limit = null; // новые периоды меняют остаток
        render();
        notifyPeriodsChanged();
    }

    function isSelectable(date) {
        return state.dayByDate.has(date) && !state.busyDates.has(date) && (isAdmin || date >= today);
    }

    function isoToday() {
        const d = new Date();
        return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
    }

    function selectedKind() {
        const input = document.querySelector('input[name="vacation-type"]:checked');
        return { value: input?.value || "auto", label: input?.dataset.label || "Автоматически" };
    }

    // Смена вида отпуска применяется к следующим периодам — выбранные не меняются.
    document.querySelectorAll('input[name="vacation-type"]').forEach((input) => {
        input.addEventListener("change", () => {
            document.querySelectorAll(".vacation-type__hint").forEach((hint) => {
                hint.hidden = hint.dataset.for !== selectedKind().value;
            });
            // Начало уже выбрано — остаток пересчитывается для нового вида.
            if (state.pendingStart) {
                loadLimit(state.pendingStart).catch(() => { });
                render();
            }
        });
    });

    function renderPeriods() {
        const box = document.getElementById("selected-periods");
        const btn = document.getElementById("confirm-btn");
        if (!box || !btn) return;

        box.innerHTML = "";

        if (state.periods.length === 0) {
            box.innerHTML = '<p class="muted">Пока ничего не выбрано</p>';
        } else {
            state.periods.forEach((p, i) => {
                const row = document.createElement("div");
                row.className = "period-row";

                const calendarDays = datesBetween(p.from, p.to).length;
                const charged = countChargeableDays(p.from, p.to);
                const note = charged === calendarDays
                    ? `${calendarDays} дн.`
                    : `${calendarDays} дн., из них праздничных ${calendarDays - charged} — не списываются`;
                row.textContent = `${p.kindLabel}: ${formatDate(p.from)} — ${formatDate(p.to)} (${note})`;

                const del = document.createElement("button");
                del.type = "button";
                del.textContent = "✕";
                del.title = "Удалить период";
                del.setAttribute("aria-label", `Удалить период ${formatDate(p.from)} — ${formatDate(p.to)}`);
                del.addEventListener("click", () => {
                    state.periods.splice(i, 1);
                    state.pendingStart = null;
                    state.limit = null;
                    render();
                    notifyPeriodsChanged();
                });
                row.appendChild(del);

                box.appendChild(row);
            });
        }

        // Разблокирует кнопку vacation_form.js — после успешного расчёта распределения.
        if (state.periods.length === 0) btn.disabled = true;

        syncCalendarToTable();
    }

    // Нерабочие праздничные дни в счёт отпуска не входят (ст. 120 ТК РФ).
    function countChargeableDays(from, to) {
        return datesBetween(from, to)
            .filter((iso) => !state.dayByDate.get(iso)?.isHoliday)
            .length;
    }

    function formatDate(iso) {
        const [y, m, d] = iso.split("-");
        return `${d}.${m}.${y}`;
    }

    const btn = document.getElementById("confirm-btn");
    if (btn) {
        btn.addEventListener("click", async () => {
            if (state.periods.length === 0) return;
            btn.disabled = true;

            // Рабочий год (и вид для «Автоматически») определяет сервер при распределении по квотам.
            const payload = {
                userId: userId,
                periods: state.periods.map((p) => ({
                    kind: p.kind,
                    startDate: p.from,
                    endDate: p.to,
                })),
            };

            try {
                const res = await fetch(`/vacations/api/v1/users/${userId}/vacations`, {
                    method: "POST",
                    headers: { "Content-Type": "application/json" },
                    body: JSON.stringify(payload),
                });

                if (!res.ok) {
                    notify(await describeFailure(res));
                    btn.disabled = false;
                    return;
                }

                window.location.href = `/vacations/users/${userId}`;
            } catch (err) {
                notify("Ошибка сети: " + err.message);
                btn.disabled = false;
            }
        });
    }

    // Текст ошибки оформления для уведомления. Приложение отвечает JSON
    // {"error": "..."} или простым текстом; HTML-страница вместо ответа —
    // сбой шлюза/прокси или истёкшая сессия портала: сырое тело показывать
    // нельзя, оно уходит в консоль для диагностики.
    async function describeFailure(res) {
        const text = await res.text();
        try {
            const data = JSON.parse(text);
            if (data && data.error) return String(data.error);
        } catch (_) {
            // тело не JSON — разбирается ниже
        }
        const trimmed = text.trim();
        if (trimmed.startsWith("<")) {
            console.error(`Оформление отпуска: HTTP ${res.status}, ответ не из приложения`, text);
            if (res.status === 401 || res.status === 403) {
                return `Не удалось оформить отпуск (ошибка ${res.status}). Возможно, сессия портала истекла — войдите заново и повторите.`;
            }
            return `Не удалось оформить отпуск (ошибка ${res.status}): шлюз вернул страницу вместо ответа. Попробуйте ещё раз; если повторяется — обратитесь к администратору (подробности в консоли браузера).`;
        }
        return trimmed || `Не удалось оформить отпуск (ошибка ${res.status}).`;
    }

    function groupByMonth(days) {
        const map = new Map();
        for (const d of days) {
            const m = parseInt(d.date.slice(5, 7), 10);
            if (!map.has(m)) map.set(m, []);
            map.get(m).push(d);
        }
        return map;
    }

    function datesBetween(from, to) {
        const out = [];
        const d = new Date(from + "T00:00:00Z");
        const end = new Date(to + "T00:00:00Z");
        while (d <= end) {
            out.push(d.toISOString().slice(0, 10));
            d.setUTCDate(d.getUTCDate() + 1);
        }
        return out;
    }

    function notifyPeriodsChanged() {
        window.dispatchEvent(new CustomEvent("periods-changed", {
            detail: { userId, periods: state.periods.slice() },
        }));
    }

    function overlaps(a, b) {
        return a.from <= b.to && b.from <= a.to;
    }

    function nextDayIso(iso) {
        const d = new Date(`${iso}T00:00:00`);
        d.setDate(d.getDate() + 1);
        return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, "0")}-${String(d.getDate()).padStart(2, "0")}`;
    }

    const KIND_LABELS = {
        base: "Базовый",
        irregular: "Ненормированный",
        seniority: "Выслуга лет",
    };

    let tableRows = [{ base: 0, irregular: 0, seniority: 0, startDate: "", endDate: "", totalDays: 0, workYear: "" }];
    let isSyncingFromTable = false;
    let tableSyncSeq = 0;

    async function calcEndDateWithCalendar(startIso, chargeableDays) {
        if (!startIso || chargeableDays <= 0) return "";

        // Подгружаем текущий и следующий год (с запасом на длинный отпуск и праздники).
        // Посимвольный набор года в поле даты в сеть не ходит: невалидный год —
        // конец периода не считается, ввод обновится следующим событием.
        const startYear = Number(startIso.slice(0, 4));
        if (!isValidCalendarYear(startYear)) return "";
        await ensureYears(startIso, `${startYear + 1}-12-31`);

        let cursor = startIso;
        let left = chargeableDays;
        let guard = 0; // защита от бесконечного цикла, если вдруг календарь пуст

        while (left > 0 && guard < 1000) {
            guard++;
            const dayInfo = state.dayByDate.get(cursor);
            // Праздничные дни не уменьшают остаток отпускных дней (не тратят квоту)
            if (!dayInfo?.isHoliday) {
                left--;
            }
            if (left > 0) {
                cursor = nextDayIso(cursor);
            }
        }
        return cursor;
    }

    async function applyTableToCalendar() {
        const seq = ++tableSyncSeq;
        isSyncingFromTable = true;
        try {
            const newPeriods = [];

            for (const row of tableRows) {
                const total = (row.base || 0) + (row.irregular || 0) + (row.seniority || 0);
                row.totalDays = total;

                if (!row.startDate || total <= 0) {
                    row.endDate = "";
                    continue;
                }

                let cursor = row.startDate;
                for (const kind of ["base", "irregular", "seniority"]) {
                    const days = row[kind] || 0;
                    if (days <= 0) continue;

                    const to = await calcEndDateWithCalendar(cursor, days);
                    if (seq !== tableSyncSeq) return; // устаревший ввод игнорируем

                    newPeriods.push({
                        from: cursor,
                        to,
                        kind,
                        kindLabel: KIND_LABELS[kind],
                    });
                    cursor = nextDayIso(to);
                }

                row.endDate = newPeriods.at(-1)?.to || "";
            }

            const trs = document.querySelectorAll("#vacation-table-editor tbody tr");
            tableRows.forEach((row, i) => {
                if (!trs[i]) return;
                trs[i].querySelector('[data-col="endDate"]').textContent = row.endDate ? formatDate(row.endDate) : "—";
                trs[i].querySelector('[data-col="totalDays"]').textContent = row.totalDays;
            });

            state.periods = newPeriods;
            state.pendingStart = null;
            state.limit = null;
            render();
            notifyPeriodsChanged();
        } catch (err) {
            // Отмена/ошибка загрузки календаря при посимвольном наборе даты:
            // не всплывает как unhandled rejection, ввод обновится следующим событием.
            console.error("vacation picker: table sync failed:", err);
        } finally {
            if (seq === tableSyncSeq) {
                isSyncingFromTable = false;
            }
        }
    }

    function syncCalendarToTable() {
        if (isSyncingFromTable) return;

        if (state.periods.length === 0) {
            tableRows = [{ base: 0, irregular: 0, seniority: 0, startDate: "", endDate: "", totalDays: 0, workYear: "" }];
            renderInputTable();
            return;
        }

        const sorted = [...state.periods].sort((a, b) => a.from.localeCompare(b.from));
        const rows = [];

        for (const p of sorted) {
            const days = countChargeableDays(p.from, p.to);
            const last = rows.at(-1);

            if (last && nextDayIso(last.endDate) === p.from && ["base", "irregular", "seniority"].includes(p.kind)) {
                last[p.kind] = (last[p.kind] || 0) + days;
                last.endDate = p.to;
                last.totalDays += days;
            } else {
                const row = { base: 0, irregular: 0, seniority: 0, startDate: p.from, endDate: p.to, totalDays: days, workYear: "" };
                if (row[p.kind] !== undefined) row[p.kind] = days;
                rows.push(row);
            }
        }

        tableRows = rows;
        renderInputTable();
    }

    function renderInputTable() {
        const box = document.getElementById("vacation-table-editor");
        if (!box) return;

        box.innerHTML = `
            <table class="allocation-table" style="width: 100%; margin-bottom: 8px;">
                <thead>
                    <tr>
                        <th>Базовый</th>
                        <th>Ненормированный</th>
                        <th>Выслуга лет</th>
                        <th>Дата начала</th>
                        <th>Дата окончания</th>
                        <th>Дней</th>
                        <th>Рабочий год</th>
                        <th></th>
                    </tr>
                </thead>
                <tbody></tbody>
            </table>
            <button type="button" class="btn" id="add-table-row-btn">+ Добавить строку</button>
        `;

        const tbody = box.querySelector("tbody");

        tableRows.forEach((row, idx) => {
            const tr = document.createElement("tr");
            tr.dataset.index = idx;
            tr.innerHTML = `
                <td><input type="number" min="0" data-field="base" value="${row.base || ""}" style="width: 70px;"></td>
                <td><input type="number" min="0" data-field="irregular" value="${row.irregular || ""}" style="width: 70px;"></td>
                <td><input type="number" min="0" data-field="seniority" value="${row.seniority || ""}" style="width: 70px;"></td>
                <td><input type="date" data-field="startDate" value="${row.startDate || ""}"></td>
                <td data-col="endDate">${row.endDate ? formatDate(row.endDate) : "—"}</td>
                <td data-col="totalDays">${row.totalDays || 0}</td>
                <td data-col="workYear">${row.workYear || "—"}</td>
                <td><button type="button" class="remove-row-btn" title="Удалить">✕</button></td>
            `;
            tbody.appendChild(tr);
        });

        tbody.addEventListener("input", (e) => {
            const tr = e.target.closest("tr");
            if (!tr) return;
            const idx = Number(tr.dataset.index);
            const field = e.target.dataset.field;

            tableRows[idx][field] = field === "startDate"
                ? e.target.value
                : Math.max(0, parseInt(e.target.value, 10) || 0);

            applyTableToCalendar();
        });

        tbody.addEventListener("click", (e) => {
            if (!e.target.classList.contains("remove-row-btn")) return;
            const idx = Number(e.target.closest("tr").dataset.index);
            tableRows.splice(idx, 1);
            if (tableRows.length === 0) {
                tableRows.push({ base: 0, irregular: 0, seniority: 0, startDate: "", endDate: "", totalDays: 0, workYear: "" });
            }
            renderInputTable();
            applyTableToCalendar();
        });

        box.querySelector("#add-table-row-btn").addEventListener("click", () => {
            tableRows.push({ base: 0, irregular: 0, seniority: 0, startDate: "", endDate: "", totalDays: 0, workYear: "" });
            renderInputTable();
        });
    }

    renderInputTable();
})();