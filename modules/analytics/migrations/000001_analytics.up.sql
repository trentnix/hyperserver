CREATE TABLE analytics_daily (
    day TEXT NOT NULL,
    dimension TEXT NOT NULL CHECK (dimension IN ('total', 'page', 'country', 'referrer')),
    name TEXT NOT NULL,
    views INTEGER NOT NULL CHECK (views > 0),
    PRIMARY KEY (day, dimension, name)
) WITHOUT ROWID;
