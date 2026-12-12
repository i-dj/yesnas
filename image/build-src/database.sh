#!/bin/sh
# Make sure YesNAS's database and role exist. Connections authenticate by the local account, so the role is named after the account that runs YesNAS;
# after the account is renamed, the old role is renamed too and the data stays.
set -eu
user=$(getent passwd 1000 | cut -d: -f1)
for _ in $(seq 30); do
    runuser -u postgres -- pg_isready -q && break
    sleep 1
done
sql() { runuser -u postgres -- psql -v ON_ERROR_STOP=1 -tAc "$1"; }
if [ -z "$(sql "select 1 from pg_roles where rolname = '$user'")" ]; then
    old=$(sql "select r.rolname from pg_database d join pg_roles r on r.oid = d.datdba
               where d.datname = 'yesnas' and r.rolname <> 'postgres'")
    if [ -n "$old" ]; then
        sql "alter role \"$old\" rename to \"$user\""
    else
        runuser -u postgres -- createuser "$user"
    fi
fi
[ -n "$(sql "select 1 from pg_database where datname = 'yesnas'")" ] ||
    runuser -u postgres -- createdb -O "$user" yesnas
