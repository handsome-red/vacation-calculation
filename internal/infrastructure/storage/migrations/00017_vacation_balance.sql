-- +goose Up

-- Фактические остатки дней отпуска по рабочим годам сотрудников.
-- Позволяет не заполнять все рабочие годы от найма — только те, где остались
-- неотгулянные дни. Если записи нет, остаток считается автоматически:
-- норма (base+seniority+irregular) − Opening − UsedVacations.

CREATE TABLE vacation_balance (
    id                   INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id              TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    work_year_start      TEXT NOT NULL, -- начало рабочего года (YYYY-MM-DD)
    work_year_end        TEXT NOT NULL, -- конец рабочего года (последний день, включительно)
    base_remaining       INTEGER NOT NULL DEFAULT 0 CHECK(base_remaining >= 0),
    seniority_remaining  INTEGER NOT NULL DEFAULT 0 CHECK(seniority_remaining >= 0),
    irregular_remaining  INTEGER NOT NULL DEFAULT 0 CHECK(irregular_remaining >= 0),
    UNIQUE(user_id, work_year_start)
);

-- Индекс для быстрого поиска баланса по сотруднику и году
CREATE INDEX idx_vacation_balance_user_year ON vacation_balance (user_id, work_year_start);

-- +goose Down

DROP TABLE vacation_balance;
