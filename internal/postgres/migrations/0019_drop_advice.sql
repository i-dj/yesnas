-- AI analysis and the weekly report have been removed: drop their saved reports and settings, including the stored API key
DROP TABLE IF EXISTS advice;
DELETE FROM settings WHERE key = 'advisor';
