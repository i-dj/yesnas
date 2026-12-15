-- How busy the graphics processor was (%), NULL where it can't be told
ALTER TABLE metrics_minute ADD COLUMN gpu real;
