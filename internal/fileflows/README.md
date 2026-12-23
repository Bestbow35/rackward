# internal/fileflows — the counts on FileFlows' own page (decision 0121)

`ParsePage` finds the four figures above FileFlows' file list (running, upcoming, finished, failed) in its web page, by
their icons, so in any language. Nil unless all four are there: a sign-in page or another version, and the reader falls
back to the Fenrus dashboard endpoint (decision 0088), which can count a file as processing long after its run ended.
Pure; `internal/media` and `internal/widgets` fetch the page (GET, no write).
