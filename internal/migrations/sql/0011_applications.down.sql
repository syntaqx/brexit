-- 0011_applications.down.sql
DROP INDEX IF EXISTS applications_current_step_idx;
DROP INDEX IF EXISTS applications_status_idx;
DROP INDEX IF EXISTS applications_customer_idx;
DROP TABLE IF EXISTS applications;
