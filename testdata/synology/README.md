# testdata/synology — M12 (decision 0026)

Synthetic, shaped after DSM 7 Web API answers recorded in py-synologydsm-api's tests (storage, network,
package list) and the API names Synology's own UI uses (Container Manager, Hyper Backup); not recorded from
a real NAS. One file per call (`internal/collector/synology` `reads`). Names are placeholders (`nas-02`,
made-up serials), addresses in 10.0.0.0/8, MACs locally administered (02-…).

`_missing.txt` is what the collector writes for a part the user can't read (here Virtual Machine Manager).

`shares.json`: `SYNO.Core.Share` list with `additional=["share_quota"]`; `share_quota_used` is MiB on btrfs
volumes (field names as used by github.com/babarot/syno). Not checked on a real NAS.

