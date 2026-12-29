# done.sh - the end of the M56 demo (W56-S09): the host's report.
until [ -f /tmp/demo-report ]; do sleep 1; done
cat /tmp/demo-report
