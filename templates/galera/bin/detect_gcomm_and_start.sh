#!/bin/bash

set -eu

# OSPRH-27031: Conditional sourcing for backwards compatibility with old pods
# where script is updated but mysql_root_auth.sh is not yet available
if [ -f /var/lib/operator-scripts/mysql_root_auth.sh ]; then
    # When this container starts, retrieve up-to-date DB credentials
    # before starting the local mysql server:
    #   - disable password check, as when this script runs,
    #     the mysql server has not started yet.
    #   - discard warning logged while fetching new credentials
    MYSQL_ROOT_AUTH_BYPASS_CHECKS=true source /var/lib/operator-scripts/mysql_root_auth.sh 2>/dev/null
else
    # Old pod restart scenario: script updated but mysql_root_auth.sh not available
    if [ -z "${DB_ROOT_PASSWORD}" ]; then
        echo "WARNING: mysql_root_auth.sh not found and DB_ROOT_PASSWORD not set" >&2
    fi
    export MYSQL_PWD="${DB_ROOT_PASSWORD}"
fi

# OSPRH-41476: mysql_root_auth.sh runs 'set +eu' and is sourced into this
# shell, so errexit has to be re-armed here for the rest of startup. Without
# it, a failure of the state report below goes unnoticed and this pod falls
# through to the gcomm URI wait loop, where the operator has no reason to
# ever send it a URI, so it idles until the startup probe kills it.
# Only errexit is restored: nounset is not needed to catch that failure.
set -e

URI_FILE=/var/lib/mysql/gcomm_uri

rm -f /var/lib/mysql/mysql.sock
rm -f $URI_FILE

# Discover the state of the local galera database and report it
# back to the galera CR so the mariadb-operator can decide how
# to start mysqld in this container.
if [ -f /var/lib/operator-scripts/report_local_galera_state.py ]; then
    LOGFILE=$(my_print_defaults mysqld | grep log-error | cut -d= -f2)
    if [ -f "${LOGFILE}" ]; then
        REPORT_ARGS="--file ${LOGFILE}"
    else
        REPORT_ARGS=""
    fi
    python3 /var/lib/operator-scripts/report_local_galera_state.py $REPORT_ARGS --push
fi

echo "Waiting for gcomm URI to be configured for this POD"
while [ ! -f $URI_FILE ]; do
    sleep 2
done

set -x
URI=$(cat $URI_FILE)
if [ "$URI" = "gcomm://" ]; then
    echo "this POD will now bootstrap a new galera cluster"
    if [ -f /var/lib/mysql/grastate.dat ]; then
        sed -i -e 's/^\(safe_to_bootstrap\):.*/\1: 1/' /var/lib/mysql/grastate.dat
    fi
else
    echo "this POD will now join cluster $URI"
fi

# OSPRH-32408: if a galera node tries to join a cluster which happens
# to be gone, it will try to connect to any node in the gcomm:// URI
# for at most pc.wait_prim_timeout seconds.
# however if /var/lib/mysql/gvwstate.dat is present, the joiner will
# try to connect indefinitely, leaving the joiner stuck if the cluster
# isn't bootstrapped.
# remove this file prior to start, as it is only useful to recover
# from a previous crash when no bootstrap orchestration is available.
rm -f /var/lib/mysql/gvwstate.dat

rm -f $URI_FILE
exec /usr/libexec/mysqld --wsrep-cluster-address="$URI"
