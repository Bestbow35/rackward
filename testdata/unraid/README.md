# testdata/unraid — M12 (decision 0026)

Synthetic, shaped after the Unraid API's GraphQL schema (`api/generated-schema.graphql`, Unraid 7.2); not
recorded from a real server. One file per query (`internal/collector/unraid` `sections`). Names are
placeholders (`tower`, made-up serials), addresses in 10.0.0.0/8, MACs locally administered (02:…).
Sizes come both as JSON numbers and as strings, as `BigInt` may arrive either way.

`shares.json`: a share's `used` is the usage of the array or pool it is on, not its own (as reported for real
servers: tinkerologie/unraid-management-agent issue 293), so the same number repeats across array shares.
