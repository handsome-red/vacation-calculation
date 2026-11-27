const KIND_LABELS = {
  base: 'Ежегодный отпуск',
  seniority: 'За выслугу лет',
  irregular: 'За ненормированный служебный день',
};

function isYearUnused(stat) {
  // Год с неиспользованными днями — есть хоть один вид с остатком.
  const totalBase   = (stat.base?.total ?? 0) - (stat.base?.blocked ?? 0);
  const totalIrreg  = (stat.irregular?.total ?? 0) - (stat.irregular?.blocked ?? 0);
  const totalSenior = (stat.seniority?.total ?? 0) - (stat.seniority?.blocked ?? 0);
  return totalBase > 0 || totalIrreg > 0 || totalSenior > 0;
}

// Детальная строка для дополнительного вида отпуска внутри рабочего года.
function renderDetailRow(stat, kind) {
  const quota = stat[kind] || {};
  const total = quota.total || 0;
  if (total === 0) return null;

  const tr = document.createElement('tr');
  tr.classList.add('year-detail-row');

  // Пустые ячейки для range + previous kinds.
  for (const prevKind of ['base']) {
    if (prevKind === kind) continue;
    const emptyTd = document.createElement('td');
    emptyTd.classList.add('balance-cell--empty');
    tr.appendChild(emptyTd);
  }

  // Ячейка с меткой вида.
  const labelTd = document.createElement('td');
  labelTd.className = 'balance-kind-label';
  labelTd.textContent = KIND_LABELS[kind];
  tr.appendChild(labelTd);

  const blocked = quota.blocked || 0;
  const reserved = quota.reserved || 0;
  const free = Math.max(0, total - blocked - reserved);

  const tdTotal = document.createElement('td');
  tdTotal.textContent = `${total}`;
  tr.appendChild(tdTotal);

  const tdBlocked = document.createElement('td');
  tdBlocked.textContent = blocked > 0 ? `${blocked}` : '';
  tr.appendChild(tdBlocked);

  const tdReserved = document.createElement('td');
  tdReserved.textContent = reserved > 0 ? `${reserved}` : '';
  tr.appendChild(tdReserved);

  const tdFree = document.createElement('td');
  tdFree.className = 'bal-free';
  tdFree.textContent = `${free}`;
  tr.appendChild(tdFree);

  return tr;
}

export function renderQuotas(rootEl, app) {
  rootEl.replaceChildren();

  if (!app.yearStats || app.yearStats.length === 0) {
    const p = document.createElement('p');
    p.textContent = 'Нет данных о рабочих годах';
    rootEl.append(p);
    return;
  }

  // Фильтруем годы с неиспользованными днями.
  const unusedYears = app.yearStats.filter(isYearUnused);

  if (unusedYears.length === 0) {
    const p = document.createElement('p');
    p.textContent = 'Нет неиспользованных дней отпуска';
    rootEl.append(p);
    return;
  }

  // Строим таблицу в стиле Excel.
  const table = document.createElement('table');
  table.className = 'vacation-balance-table';

  // Заголовок.
  const thead = document.createElement('thead');
  thead.innerHTML = `
    <tr class="balance-header-top">
      <th class="col-range">Рабочий год</th>
      <th class="col-base">Ежегодный<br>отпуск</th>
      <th class="col-irreg">За ненормированный<br>служебный день</th>
      <th class="col-seniority">За выслугу лет</th>
    </tr>
    <tr class="balance-header-bot">
      <th></th>
      <th>Total | Списано | Заявка | Свободно</th>
      <th>Total | Списано | Заявка | Свободно</th>
      <th>Total | Списано | Заявка | Свободно</th>
    </tr>`;
  table.appendChild(thead);

  // Тело таблицы.
  const tbody = document.createElement('tbody');
  for (const stat of unusedYears) {
    // Основная строка.
    const mainRow = document.createElement('tr');
    mainRow.classList.add('year-main-row');

    // Диапазон рабочего года.
    const tdRange = document.createElement('td');
    tdRange.className = 'balance-range';
    tdRange.textContent = stat.year;
    mainRow.appendChild(tdRange);

    // По видам отпуска (3 столбца).
    for (const kind of ['base', 'irregular', 'seniority']) {
      const quota = stat[kind] || {};
      const total = quota.total || 0;
      const blocked = quota.blocked || 0;
      const reserved = quota.reserved || 0;
      const free = Math.max(0, total - blocked - reserved);
      const hasRemaining = total > 0;

      if (!hasRemaining) {
        // Пустая ячейка.
        mainRow.appendChild(document.createElement('td'));
        continue;
      }

      const cell = document.createElement('td');
      cell.classList.add('balance-cell');

      // Формируем блок значений.
      const spanTotal = document.createElement('span');
      spanTotal.className = 'bal-total';
      spanTotal.textContent = `${total}`;
      cell.appendChild(spanTotal);

      if (blocked > 0) {
        const br1 = document.createElement('br');
        cell.appendChild(br1);
        const spanBlocked = document.createElement('span');
        spanBlocked.className = 'bal-blocked';
        spanBlocked.textContent = `${blocked}`;
        cell.appendChild(spanBlocked);
      }

      if (reserved > 0) {
        const br2 = document.createElement('br');
        cell.appendChild(br2);
        const spanReserved = document.createElement('span');
        spanReserved.className = 'bal-reserved';
        spanReserved.textContent = `${reserved}`;
        cell.appendChild(spanReserved);
      }

      // Всегда показываем свободный остаток.
      const br3 = document.createElement('br');
      cell.appendChild(br3);
      const spanFree = document.createElement('span');
      spanFree.className = 'bal-free';
      spanFree.textContent = `${free}`;
      cell.appendChild(spanFree);

      mainRow.appendChild(cell);
    }

    tbody.appendChild(mainRow);

    // Детальные строки для дополнительных видов (если основной — base, то покажем irregular и seniority отдельно ниже).
    // Но поскольку у нас одна основная строка уже содержит все виды — детальное представление только если нужно больше места.
    // Пропускаем детальное представление, так как основная строка уже всё показывает.
  }

  table.appendChild(tbody);
  rootEl.appendChild(table);
}
