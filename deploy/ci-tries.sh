# tries, for the CI scripts (deploy/ci-security.sh sources this file).
#
#   tries "<exit codes that mean it ran>" <command> [args…]
#
# Runs the command up to $TRIES times (3), until it exits with one of the
# codes given, pausing $TRIES_PAUSE seconds (15), then twice that, between
# tries. Returns 0 once it has, or the last exit code. For the security
# scanners that read an online database (govulncheck, OSV-Scanner, npm audit): one
# dropped connection or a busy server used to end their step, and a scanner
# that stopped part way could leave JSON that read as clean.
# Tested by tools/ci/ci-tries.test.mjs.
tries() {
  _ok=$1
  shift
  _n=1
  case $- in *e*) _errexit=1 ;; *) _errexit=0 ;; esac
  while :; do
    set +e
    "$@"
    _code=$?
    [ "$_errexit" = 1 ] && set -e
    case " $_ok " in *" $_code "*) return 0 ;; esac
    if [ "$_n" -ge "${TRIES:-3}" ]; then
      echo "    $1 failed $_n times (exit $_code)"
      return "$_code"
    fi
    _wait=$((_n * ${TRIES_PAUSE:-15}))
    echo "    $1 exited $_code (try $_n of ${TRIES:-3}); trying again in $_wait s"
    sleep "$_wait"
    _n=$((_n + 1))
  done
}
