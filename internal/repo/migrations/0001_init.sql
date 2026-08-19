-- 0001_init.sql — 初始 schema(11 张业务表)。
-- PRAGMA 由 repo.Open 设置; schema_migrations 由代码维护, 不在此文件。

CREATE TABLE IF NOT EXISTS staff (
  id            INTEGER PRIMARY KEY,
  name          TEXT NOT NULL,
  phone         TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  role          TEXT NOT NULL CHECK (role IN ('owner','clerk')),
  created_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS customers (
  id         INTEGER PRIMARY KEY,
  name       TEXT NOT NULL,
  phone      TEXT NOT NULL UNIQUE,
  note       TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS categories (
  id               INTEGER PRIMARY KEY,
  name             TEXT NOT NULL UNIQUE,
  base_price_cents INTEGER NOT NULL CHECK (base_price_cents > 0),
  est_hours        INTEGER NOT NULL DEFAULT 48,
  active           INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS fabrics (
  id    INTEGER PRIMARY KEY,
  name  TEXT NOT NULL UNIQUE,
  coeff REAL NOT NULL CHECK (coeff >= 0.5 AND coeff <= 3.0)
);

CREATE TABLE IF NOT EXISTS addons (
  id          INTEGER PRIMARY KEY,
  name        TEXT NOT NULL,
  price_cents INTEGER NOT NULL,
  active      INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS orders (
  id             INTEGER PRIMARY KEY,
  ticket_no      TEXT NOT NULL UNIQUE,
  customer_id    INTEGER NOT NULL REFERENCES customers(id),
  staff_id       INTEGER NOT NULL REFERENCES staff(id),
  urgent         INTEGER NOT NULL DEFAULT 0,
  status         TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open','completed','canceled')),
  discount_kind  TEXT NOT NULL DEFAULT 'none' CHECK (discount_kind IN ('none','percent','amount')),
  discount_value INTEGER NOT NULL DEFAULT 0,
  subtotal_cents INTEGER NOT NULL,
  total_cents    INTEGER NOT NULL,
  promised_at    TEXT NOT NULL,
  picked_at      TEXT,
  canceled_at    TEXT,
  created_at     TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS order_items (
  id           INTEGER PRIMARY KEY,
  order_id     INTEGER NOT NULL REFERENCES orders(id),
  tag_no       TEXT NOT NULL UNIQUE,
  category_id  INTEGER NOT NULL REFERENCES categories(id),
  fabric_id    INTEGER NOT NULL REFERENCES fabrics(id),
  color        TEXT NOT NULL DEFAULT '',
  flaw_note    TEXT NOT NULL DEFAULT '',
  price_cents  INTEGER NOT NULL,
  status       TEXT NOT NULL DEFAULT 'received'
               CHECK (status IN ('received','sorted','washing','ironing','qc','shelved','picked')),
  shelf_code   TEXT NOT NULL DEFAULT '',
  rework_count INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS item_addons (
  item_id     INTEGER NOT NULL REFERENCES order_items(id),
  addon_id    INTEGER NOT NULL REFERENCES addons(id),
  price_cents INTEGER NOT NULL,
  PRIMARY KEY (item_id, addon_id)
);

CREATE TABLE IF NOT EXISTS status_logs (
  id          INTEGER PRIMARY KEY,
  item_id     INTEGER NOT NULL REFERENCES order_items(id),
  from_status TEXT NOT NULL DEFAULT '',
  to_status   TEXT NOT NULL,
  staff_id    INTEGER NOT NULL REFERENCES staff(id),
  note        TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS notifications (
  id            INTEGER PRIMARY KEY,
  order_id      INTEGER NOT NULL REFERENCES orders(id),
  phone         TEXT NOT NULL,
  kind          TEXT NOT NULL CHECK (kind IN ('ready','overdue')),
  body          TEXT NOT NULL,
  status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','sent','failed')),
  attempts      INTEGER NOT NULL DEFAULT 0,
  next_retry_at TEXT NOT NULL,
  last_error    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL,
  sent_at       TEXT
);

CREATE TABLE IF NOT EXISTS sessions (
  token      TEXT PRIMARY KEY,
  staff_id   INTEGER NOT NULL REFERENCES staff(id),
  expires_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_items_order  ON order_items(order_id);
CREATE INDEX IF NOT EXISTS idx_items_status ON order_items(status);
CREATE INDEX IF NOT EXISTS idx_notif_due    ON notifications(status, next_retry_at);
CREATE INDEX IF NOT EXISTS idx_logs_item    ON status_logs(item_id);
