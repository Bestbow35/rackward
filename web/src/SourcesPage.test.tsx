import { renderToStaticMarkup } from "react-dom/server";
import { expect, it } from "vitest";
import type { CertificateCheck } from "./api";
import { CertificateNote } from "./SourcesPage";

const pin = (byte: string) => Array(32).fill(byte).join(":");
const check = (over: Partial<CertificateCheck>): CertificateCheck => ({
  state: "untrusted", insecure: false, sha256: pin("AB"), remember: true, message: "Self-signed.", ...over,
});
const note = (result: CertificateCheck | null, remembered: string, more: { off?: boolean; canLook?: boolean } = {}) =>
  renderToStaticMarkup(
    <CertificateNote
      cert={{ checking: false, message: result?.message ?? "", tone: "muted", look: () => {}, result, canLook: more.canLook ?? true }}
      pin={remembered}
      off={more.off ?? false}
      onRemember={() => {}}
    />,
  );

it("offers to read a saved source's certificate, and then to remember it", () => {
  expect(note(null, "")).toContain("Check the certificate");
  expect(note(null, "", { canLook: false })).not.toContain("<button");
  const html = note(check({}), "");
  expect(html).toContain(pin("AB"));
  expect(html).toContain("Remember this certificate");
});

it("says what not verifying means, whatever the check would have done", () => {
  const html = note(check({}), "", { off: true });
  expect(html).toContain("impostor");
  expect(html).not.toContain("Self-signed.");
  expect(html).toContain("Remember this certificate");
});

it("asks nothing when the certificate is the remembered one, however it was written", () => {
  for (const p of [pin("AB"), pin("AB").toLowerCase(), pin("ab").replaceAll(":", "")]) {
    const html = note(check({}), p);
    expect(html).not.toContain("<button");
    expect(html).toContain(pin("AB")); // whole, to compare: the field cuts it off
  }
});

it("warns before it offers a certificate that replaces the remembered one", () => {
  const html = note(check({}), pin("CD"));
  expect(html).toContain('class="bad"');
  expect(html).toContain("another certificate than the remembered one");
  expect(html).toContain("Remember this certificate");
  expect(html).not.toContain("Self-signed.");
});

it("offers the usual verification once the certificate is a trusted one", () => {
  const html = note(check({ state: "trusted", remember: undefined, message: "Trusted." }), pin("CD"));
  expect(html).toContain("Verify it as usual");
  expect(html).not.toContain("Remember this certificate");
  expect(note(check({ state: "trusted", message: "Trusted." }), "")).not.toContain("<button");
});
