-- Create Portr's database and its two users. Run once as the cluster's admin:
--   psql "<admin connection string>" -f database.sql
-- PostgreSQL 16 or newer.
\set ON_ERROR_STOP on
\prompt 'Password for portr: ' portr_password
\prompt 'Password for portr_backup: ' backup_password

create role portr login password :'portr_password';
create role portr_backup login password :'backup_password';
grant portr to current_user with set true;
create database portr owner portr;

\connect portr
set role portr;
revoke connect, temporary on database portr from public;
grant connect on database portr to portr_backup;

-- Backups can read every table that Portr's migrations create, and nothing else.
alter default privileges in schema public grant select on tables to portr_backup;
alter default privileges in schema public grant select on sequences to portr_backup;
