// Display only. The API, logs and the original errors keep their exact values.
// Match fixed Rackward wording, never translate arbitrary fragments of a server response.
import { language, t, tc } from "./i18n";
import { collectorText } from "./collectorText";

const messages = new Map([
  ["source setup isn't available", t("source setup isn't available")],
  ["could not load the sources", t("could not load the sources")],
  ["a source with that name exists", t("a source with that name exists")],
  ["no such source", t("no such source")],
  ["could not save", t("could not save")],
  ["a test is already running", t("a test is already running")],
  ["this source is defined in config.yaml: edit it there", t("this source is defined in config.yaml: edit it there")],
  ["no secret key: sources can't be added in the UI", t("no secret key: sources can't be added in the UI")],
  ["unknown source kind", t("unknown source kind")],
  ["a stored secret can't be read (the secret key changed?): enter it again", t("a stored secret can't be read (the secret key changed?): enter it again")],
  ["letters, digits, spaces and . _ ( ) - (up to 63)", t("letters, digits, spaces and . _ ( ) - (up to 63)")],
  ["enter it again: the address changed, and a stored secret isn't sent to another one", t("enter it again: the address changed, and a stored secret isn't sent to another one")],
  ["must be a whole number", t("must be a whole number")],
  ["leave the username and password out of the address: they'd be stored unencrypted. They have their own fields", t("leave the username and password out of the address: they'd be stored unencrypted. They have their own fields")],
  ["check the settings", t("check the settings")],
  ["required", t("required")],
  ["not used: only the certificate in cert_sha256 is accepted", t("not used: only the certificate in cert_sha256 is accepted")],
  ["not used: the address isn't https", t("not used: the address isn't https")],
  ["needs username + password, or api_key", t("needs username + password, or api_key")],
  ["needs both username and password, or neither", t("needs both username and password, or neither")],
  ["username and password go together (or neither)", t("username and password go together (or neither)")],
  ["username and password go together (or neither, when the agent has no basic auth)", t("username and password go together (or neither, when the agent has no basic auth)")],
  ["leave the login out of the address: use username and password", t("leave the login out of the address: use username and password")],
  ["the address carries a login: put the username and password in their own settings", t("the address carries a login: put the username and password in their own settings")],
  ["must be at least 8 characters (SNMPv3 rejects shorter ones)", t("must be at least 8 characters (SNMPv3 rejects shorter ones)")],
  ["requires auth_protocol (SNMPv3 has no privacy without auth)", t("requires auth_protocol (SNMPv3 has no privacy without auth)")],
  ["must start with SHA256: (leave it empty and test: the message shows the system's)", t("must start with SHA256: (leave it empty and test: the message shows the system's)")],
  ["rest isn't supported: TrueNAS 25.04+ answers API keys over JSON-RPC only (decision 0005, 0016); use jsonrpc", t("rest isn't supported: TrueNAS 25.04+ answers API keys over JSON-RPC only (decision 0005, 0016); use jsonrpc")],
  ["TLS certificate verification is disabled", t("TLS certificate verification is disabled")],
  ["plain http: credentials are sent unencrypted", t("plain http: credentials are sent unencrypted")],
  ["plain http: the password is sent unencrypted", t("plain http: the password is sent unencrypted")],
  ["plain http: the password is sent unencrypted (plugs have no HTTPS)", t("plain http: the password is sent unencrypted (plugs have no HTTPS)")],
  ["SwitchOS supports only plain HTTP (digest auth): keep its management on a trusted VLAN", t("SwitchOS supports only plain HTTP (digest auth): keep its management on a trusted VLAN")],
  ["empty: the switch accepts a blank admin password — anyone on the network can reconfigure it; set one on the System tab", t("empty: the switch accepts a blank admin password — anyone on the network can reconfigure it; set one on the System tab")],
  ["empty: keep Caddy's admin API behind the read-only window with a password (setup guide §11b)", t("empty: keep Caddy's admin API behind the read-only window with a password (setup guide §11b)")],
  ["root can change the router: make a read-only rpcd login (setup guide §5a)", t("root can change the router: make a read-only rpcd login (setup guide §5a)")],
  ["ubnt is EdgeOS's administrator: make a user with the level Operator (setup guide §5g)", t("ubnt is EdgeOS's administrator: make a user with the level Operator (setup guide §5g)")],
  ["Write the address with https:// or http:// to check its certificate.", t("Write the address with https:// or http:// to check its certificate.")],
  ["Not an https address, so there's no certificate to verify.", t("Not an https address, so there's no certificate to verify.")],
  ["The address has no host name.", t("The address has no host name.")],
  ["Couldn't check the certificate: none was presented.", t("Couldn't check the certificate: none was presented.")],
  ["The certificate is trusted, so it will be verified.", t("The certificate is trusted, so it will be verified.")],
  ["Self-signed (or from a private authority this host doesn't know), so Rackward remembers this certificate and accepts no other. To be sure it's the right server, compare the fingerprint below with the one your browser shows for its certificate.", t("Self-signed (or from a private authority this host doesn't know), so Rackward remembers this certificate and accepts no other. To be sure it's the right server, compare the fingerprint below with the one your browser shows for its certificate.")],
  ["this FRITZ!Box offers no Hosts service over TR-064", t("this FRITZ!Box offers no Hosts service over TR-064")],
  ["the mesh names no main node", t("the mesh names no main node")],
]);

const connection = new Map([
  ["connection refused", t("connection refused")],
  ["connection reset", t("connection reset")],
  ["connection reset by peer", t("connection reset by peer")],
  ["no such host", t("no such host")],
  ["host unreachable", t("host unreachable")],
  ["network unreachable", t("network unreachable")],
  ["network is unreachable", t("network is unreachable")],
  ["no route to host", t("no route to host")],
  ["i/o timeout", t("i/o timeout")],
  ["context deadline exceeded", t("context deadline exceeded")],
  ["context canceled", t("context canceled")],
  ["permission denied", t("permission denied")],
  ["no such file or directory", t("no such file or directory")],
  ["server gave HTTP response to HTTPS client", t("server gave HTTP response to HTTPS client")],
  ["certificate signed by unknown authority", t("certificate signed by unknown authority")],
  ["certificate has expired or is not yet valid", t("certificate has expired or is not yet valid")],
  ["HTTP 401 (check credentials)", t("HTTP 401 (check credentials)")],
  ["HTTP 403 (account lacks a read privilege for this endpoint)", t("HTTP 403 (account lacks a read privilege for this endpoint)")],
  ["it didn't call in time", t("it didn't call in time")],
  ["the job said it failed", t("the job said it failed")],
  ["down in Healthchecks: open the check there to see why", t("down in Healthchecks: open the check there to see why")],
]);

const requirements = new Map([
  ["must be a port (1-65535)", t("must be a port (1-65535)")],
  ["must be an absolute URL", t("must be an absolute URL")],
  ["must be an absolute http(s) URL", t("must be an absolute http(s) URL")],
  ["must be http(s)://host:port or in-cluster", t("must be http(s)://host:port or in-cluster")],
  ["must be http(s)://host:port", t("must be http(s)://host:port")],
  ["must be http(s)://… or file:///path", t("must be http(s)://… or file:///path")],
  ["a file URL needs an absolute path: file:///var/lib/backup/status.json", t("a file URL needs an absolute path: file:///var/lib/backup/status.json")],
  ["must be tcp://host:port, unix:///path, or http(s)://", t("must be tcp://host:port, unix:///path, or http(s)://")],
  ["must be the plug's address, http://10.0.0.40", t("must be the plug's address, http://10.0.0.40")],
  ["must be user@realm!tokenname", t("must be user@realm!tokenname")],
  ["must look like user@realm!tokenname", t("must look like user@realm!tokenname")],
  ["scheme must be https (or http)", t("scheme must be https (or http)")],
  ["url must be http(s)://host[:port]", t("url must be http(s)://host[:port]")],
]);

/** Retain the operation, host, port and path when the underlying network error is known. */
export function connectionText(text: string): string {
  const pos = text.lastIndexOf(": ");
  const start = pos < 0 ? 0 : pos + 2;
  const tls = "tls: failed to verify certificate: x509: ";
  const at = text.indexOf(tls);
  if (at >= 0 && language !== "en") {
    const reason = text.slice(at + tls.length);
    return text.slice(0, at) + t("TLS certificate not trusted: {reason}", { reason: connection.get(reason) ?? reason });
  }
  const last = text.slice(start);
  const why = connection.get(last);
  if (why) {
    const dial = /^(.*?)(?:dial tcp )(\S+): (?:connect: )?$/.exec(text.slice(0, start));
    if (dial && language !== "en") return dial[1] + t("TCP connection to {address}: {error}", { address: dial[2]!, error: why });
    return text.slice(0, start) + why;
  }
  const collector = tc("collector", last);
  if (collector !== last) return text.slice(0, start) + collector;
  const pin = /(?:^|: )the server's certificate isn't the remembered one \(cert_sha256\): it presents ([\da-f:]+)$/i.exec(text);
  if (pin) return text.slice(0, pin.index) + (pin[0].startsWith(": ") ? ": " : "") +
    t("the server's certificate isn't the remembered one (cert_sha256): it presents {fingerprint}", { fingerprint: pin[1]! });
  return text;
}

function sourceMessage(text: string): string {
  const fixed = messages.get(text);
  if (fixed) return fixed;
  const got = text.indexOf(", got ");
  if (got > 0) {
    const rule = text.slice(0, got);
    const value = text.slice(got + 6);
    const requirement = requirements.get(rule);
    if (requirement) return t("{requirement}, got {value}", { requirement, value });
    if (rule.startsWith("must be one of ")) return t("must be one of {options}, got {value}", { options: rule.slice("must be one of ".length), value });
  }
  if (text.startsWith("not a setting of ")) return t("not a setting of {kind}", { kind: text.slice("not a setting of ".length) });
  if (text.startsWith("Couldn't check the certificate: ")) {
    return t("Couldn't check the certificate: {error}", { error: connectionText(text.slice("Couldn't check the certificate: ".length)) });
  }
  const validity = /^The certificate is from a trusted authority but is only valid from (\d{4}-\d{2}-\d{2}) to (\d{4}-\d{2}-\d{2})\. Renew it \(or check this host's clock\)\. To connect anyway, remember this certificate\.$/.exec(text);
  if (validity) return t("The certificate is from a trusted authority but is only valid from {start} to {end}. Renew it (or check this host's clock). To connect anyway, remember this certificate.", {
    start: validity[1]!, end: validity[2]!,
  });
  const name = /^The certificate is trusted but isn't made for (\S+)\.(?: It's for (.+): use that name in the address\.)? To connect anyway, remember this certificate\.$/.exec(text);
  if (name) return [
    t("The certificate is trusted but isn't made for {host}.", { host: name[1]! }),
    name[2] && t("It's for {names}: use that name in the address.", { names: name[2] }),
    t("To connect anyway, remember this certificate."),
  ].filter(Boolean).join(" ");
  const login = /^unifi login refused \(HTTP (\d{3})\): check username\/password; MFA must be off for this account$/.exec(text);
  if (login) return t("unifi login refused (HTTP {code}): check username/password; MFA must be off for this account", { code: login[1]! });
  if (text.startsWith("answer not understood: ")) return t("answer not understood: {error}", { error: text.slice("answer not understood: ".length) });
  const tr064 = /^fritzbox: TR-064 isn't answering at (\S+) \(Home Network › Network › Network Settings › Allow access for applications\): (.+)$/.exec(text);
  if (tr064) return t("fritzbox: TR-064 isn't answering at {address} (Home Network › Network › Network Settings › Allow access for applications): {error}", {
    address: tr064[1]!, error: connectionText(tr064[2]!),
  });
  const wan = /^wan: turn on Home Network › Network › Network Settings › Transmit status information over UPnP \((.+)\)$/.exec(text);
  if (wan) return t("wan: turn on Home Network › Network › Network Settings › Transmit status information over UPnP ({error})", { error: connectionText(wan[1]!) });
  const mesh = /^velop: this Linksys \((.+), firmware (.+)\) isn't a Velop mesh Rackward can read$/.exec(text);
  if (mesh) return t("velop: this Linksys ({model}, firmware {version}) isn't a Velop mesh Rackward can read", { model: mesh[1]!, version: mesh[2]! });
  const collector = collectorText(text, connectionText);
  return collector === text ? connectionText(text) : collector;
}

export function sourceDiagnostic(text: string): string {
  if (!text || language === "en") return text;
  // ErrInvalid joins field-specific validation errors on save. Test sends the same errors individually.
  const direct = sourceMessage(text);
  if (direct !== text || !/^[a-z_]+: /.test(text)) return direct;
  return text.split(/; (?=[a-z_]+: )/).map((part) => {
    const split = part.indexOf(": ") + 2;
    return part.slice(0, split) + sourceMessage(part.slice(split));
  }).join("; ");
}
