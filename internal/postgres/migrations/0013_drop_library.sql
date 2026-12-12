-- Albums and media have been removed, so the media library tables and settings are no longer needed
DROP TABLE IF EXISTS library;
DELETE FROM settings WHERE key IN ('library', 'library_zone');
