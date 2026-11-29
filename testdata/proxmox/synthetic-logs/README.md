# proxmox/synthetic-logs — SYNTHETIC (hand-written)
Log files read by `FetchLogs` (decision 0021), hand-written in the shapes PVE 9.2 returned on the lab
(2026-11-22): `/cluster/tasks` (`logs/cluster-tasks.json`), `/nodes/<node>/journal`
(`logs/nodes/<node>/journal.json`: cursor lines first and last, then `Mmm dd hh:mm:ss host app[pid]: text`
in the node's timezone) and `/nodes/<node>/time` (`nodes/<node>/time.json`, here `Etc/GMT+5`). The journal
mixes the lines that matter with routine ones (pvestatd, cron, bridge ports, systemd, PVE ticket renewals),
which are dropped. Names and addresses are fake. The scrubber never produces log files.
