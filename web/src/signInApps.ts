// The sign-in apps the setup knows (decision 0146): what to enter there, and what each one is particular about. The steps are
// from the apps' own guides; docs/setup-guide.md has the same ones.
import { t } from "./i18n";
export type SignInAppId = "pocket-id" | "authentik" | "authelia" | "other";

export interface SignInAppKind {
  id: SignInAppId;
  label: string;
  about: string;
  /** What its address looks like. */
  issuer: string;
  /** Said under the admin group's field. */
  group: string;
}

export const signInApps: SignInAppKind[] = [
  { id: "pocket-id", label: "Pocket ID", about: t("Passkeys instead of passwords"), issuer: "https://id.example.com", group: t("The group's name in Pocket ID, not its friendly name.") },
  { id: "authentik", label: "authentik", about: t("Users, groups and many ways to sign in"), issuer: "https://auth.example.com/application/o/rackward/", group: t("The group's name in authentik.") },
  { id: "authelia", label: "Authelia", about: t("Set up in its configuration file"), issuer: "https://auth.example.com", group: t("The group's name in Authelia. The client needs the groups scope.") },
  { id: "other", label: t("Another app"), about: t("Anything with OpenID Connect"), issuer: "https://login.example.com", group: t("The group's name, as the app sends it.") },
];

/** Where the app sends people back to; "" = not an address. */
export function returnAddress(origin: string): string {
  return origin && `${origin}/api/oidc/callback`;
}

/** Rackward's address out of a return address. */
export function originOf(redirect: string): string {
  try {
    return new URL(redirect).origin;
  } catch {
    return "";
  }
}

/** Which of the apps is set up: by its address, else by its name. */
export function kindOf(name: string, issuer: string): SignInAppId {
  if (issuer.includes("/application/o/")) return "authentik";
  const n = name.toLowerCase().replaceAll(" ", "-");
  return signInApps.find((a) => a.id !== "other" && n.includes(a.id))?.id ?? "other";
}

const yaml = (s: string) => `'${s.replaceAll("'", "''")}'`;

/** The client for Authelia's configuration file. */
export function autheliaClient(redirect: string): string {
  return `identity_providers:
  oidc:
    clients:
      - client_id: 'rackward'
        client_name: 'Rackward'
        client_secret: '$pbkdf2-sha512$…'   # the digest from the command above
        public: false
        authorization_policy: 'two_factor'
        require_pkce: true
        pkce_challenge_method: 'S256'
        redirect_uris:
          - ${yaml(redirect)}
        scopes:
          - 'openid'
          - 'profile'
          - 'email'
          - 'groups'
        response_types:
          - 'code'
        grant_types:
          - 'authorization_code'
        token_endpoint_auth_method: 'client_secret_basic'`;
}

export const autheliaSecretCommand =
  "authelia crypto hash generate pbkdf2 --variant sha512 --random --random.length 72 --random.charset rfc3986";
