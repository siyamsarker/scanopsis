# Sign in with GitLab

Let people sign in to Scanopsis with their GitLab account. This guide connects
Scanopsis to your GitLab as an OpenID Connect client, so Scanopsis never sees a
GitLab password.

**Audience:** Operators · **Back to:** [README](../../README.md) · [All guides](../../README.md#documentation)

---

## Before you start

You need:

- A running Scanopsis with the setup finished. See the [getting started
  guide](../getting-started.md).
- `SCANOPSIS_PUBLIC_URL` set to the address people open in the browser, for
  example `https://scanopsis.example.com`. GitLab sends people back to this
  address.
- A network path from Scanopsis to your GitLab, for example
  `https://gitlab.example.com`. Scanopsis calls GitLab itself to read its OpenID
  Connect configuration, to exchange the sign-in code and to read the user's
  groups.
- A GitLab administrator, or the Owner of a group, to create the application.

If your GitLab uses a certificate from an internal certificate authority, set
`SCANOPSIS_CA_FILE` first, see [configuration](../configuration.md). Scanopsis
has no option to skip certificate checks.

Local accounts keep working next to GitLab sign-in. Keep at least one
administrator as a local account, so you can still sign in when GitLab is down.

## Step 1. Create the application in GitLab

Menu names differ a little between GitLab versions. If you cannot find one,
check the GitLab documentation for your version.

1. In GitLab, open **Admin area > Applications** and select **Add new
   application**. To own the application in a group instead, open the group,
   then **Settings > Applications**.
2. Fill in the form:
   - **Name**: `Scanopsis`.
   - **Redirect URI**: your public URL plus `/api/v1/auth/gitlab/callback`, for
     example `https://scanopsis.example.com/api/v1/auth/gitlab/callback`.
     Scheme, host and port must match `SCANOPSIS_PUBLIC_URL` exactly.
   - **Confidential**: selected. Scanopsis is a server application and keeps the
     secret safe.
   - **Scopes**: `openid`, `profile` and `email`, and nothing else.
3. Save the application.
4. Copy the **Application ID** and the **Secret**. GitLab may show the secret
   only once. If you lose it, renew the secret in GitLab.

The application now appears in the list with the three scopes.

## Step 2. Enter the application in Scanopsis

1. Sign in to Scanopsis as an administrator and open **Settings**.
2. In the section **GitLab**, fill in:
   - **GitLab URL** (`gitlab.url`): the base URL of your GitLab, for example
     `https://gitlab.example.com`, without a path.
   - **Application ID** (`gitlab.client_id`): the application ID.
   - **Application secret** (`gitlab.client_secret`): the secret. Scanopsis stores it encrypted and never
     shows it again.
   - **Groups that may sign in** (`gitlab.allowed_groups`): the groups whose
     members may sign in, one per line. Read [Choose who may sign in](#choose-who-may-sign-in) first. If you
     leave it empty, every user of your GitLab can sign in.
3. Select **Save changes**. The page shows "Settings saved" and how many
   changes apply now, for example "3 changes apply now." No restart is needed.

If saving fails, the page names the field:

- "Required when other GitLab sign-in settings are set." The URL, the
  application ID and the secret must all be filled in.
- "Group path ... must not start or end with a slash." or "Group path ... must
  not contain spaces." A group needs its plain full path, such as
  `security/appsec`.

Instead of the Settings page, you can seed these values with
`SCANOPSIS_GITLAB_URL`, `SCANOPSIS_GITLAB_CLIENT_ID`,
`SCANOPSIS_GITLAB_CLIENT_SECRET` and `SCANOPSIS_GITLAB_ALLOWED_GROUPS`
(comma-separated). A seed is saved at every start for a setting that has no
saved value, so it applies only while the setting was never saved on the
Settings page. See [configuration](../configuration.md).

## Step 3. Turn GitLab sign-in on

GitLab sign-in stays off until an administrator switches it on, also when the
GitLab URL, the Application ID and the secret are set. Installations upgraded
from an earlier version that already had GitLab sign-in set up keep it on, and
so does a restored backup of an earlier version that had it set up. There the
upgrade saved the switch, and the page shows it as saved by Scanopsis (The
server itself).

1. In **Settings**, section **Sign-in**, turn **GitLab accounts**
   (`auth.gitlab_login_enabled`) on.
2. Select **Save changes**.

While **GitLab accounts** is on but the GitLab URL, the Application ID or the
secret is not saved yet, the page says under the switch: "Not active yet: fill
in the GitLab URL, Application ID and Application secret in the GitLab
section."

Instead of the switch, you can set `SCANOPSIS_GITLAB_LOGIN_ENABLED=true` in
the environment. Like the other seeds, it applies only while the switch has no
saved value: not after a save on the Settings page, and not on an installation
where the upgrade saved it. Reset the switch on the Settings page to let the
variable apply.

## Step 4. Check that it works

Scanopsis lets in only the GitLab users an administrator added, unless GitLab
sign-up is on (see [who gets an account](#who-gets-an-account)). Add yourself
first: open **Users**, select **Add person**, choose **GitLab user**, type your
GitLab username and select **Add person**.

1. Ask Scanopsis which sign-in methods it offers:

   ```sh
   curl -s https://scanopsis.example.com/api/v1/auth/methods
   ```

   It prints:

   ```json
   {"gitlab":true,"local":true}
   ```

   If `gitlab` is `false`, **GitLab accounts** is off, or the URL, the
   application ID or the secret is missing. Check the Settings page.

2. Open a private browser window and go to your Scanopsis address. The sign-in
   page shows **Sign in with GitLab**.
3. Select it. GitLab asks you to sign in and to authorize Scanopsis.
4. After you authorize, you come back to Scanopsis on the page **Set up
   two-factor sign-in**. Scan the QR code with an authenticator app, enter the
   code and save your recovery codes, as in the [getting started
   guide](../getting-started.md).

You reach the home page. On the **Users** page, your account now has the
sign-in method **GitLab**, the role you chose and the time of your sign-in,
instead of "Waiting for first sign-in".

If something fails, see [Troubleshooting](#troubleshooting).

## Who gets an account

At the first sign-in with GitLab, after the [group check](#choose-who-may-sign-in),
Scanopsis looks for the person's account in this order:

1. **Added by an administrator.** On the **Users** page, **Add person** with
   **GitLab user** adds someone by GitLab username, with a role (Viewer unless
   you choose Admin). The username must be one GitLab allows: letters, digits,
   `_`, `-` and `.`, not starting with `-` and not ending in `.`, `.git` or
   `.atom`. Until the first sign-in the row says "Waiting for first
   sign-in". The first GitLab user who signs in with that username, in any
   letter case, through the GitLab URL saved when you added them, gets this
   account and its role. From then on the account belongs to that GitLab user
   for good, whatever username they use later.
2. **GitLab sign-up.** Anyone else gets an account with the role **Viewer**,
   but only while **GitLab sign-up** is on. The audit log says of that
   sign-in that it got a Viewer account through GitLab sign-up.
3. **Refused.** Otherwise the sign-in page says "Your GitLab account has not
   been added to Scanopsis. Ask an administrator to add you." The audit log
   records a failed sign-in with the reason `not_added`, and no account is
   created.

Every account is tied to the numeric GitLab user ID and to your GitLab URL.
The username, the name and the e-mail address come from GitLab at every
sign-in.

Scanopsis ties an added entry by username only, so it matters which
username you add:

- Add the exact username the person has in GitLab today. Check it on their
  GitLab profile just before you add them.
- The entry, and its role, go for good to whoever first signs in with that
  username. GitLab lets people rename themselves, and lets someone else take
  a name that was freed. If the person renamed themselves and someone else
  took the old name before the first sign-in, that other person gets the
  account.
- So add people shortly before they sign in, and delete entries that wait
  for a long time. For an administrator, you can add them as a viewer and
  make them an admin once you checked who signed in: the audit log shows
  that sign-in with the GitLab user ID.

A mistyped name could also belong to someone else on your GitLab. Remove an
entry that is still waiting with **Delete user** if it is wrong. Scanopsis
refuses to add a username that a GitLab user of the same GitLab URL already
has in Scanopsis, waiting or signed in. If someone who already has an account
renames themselves in GitLab to a username an administrator added, they keep
their own account and its role at the next sign-in, and Scanopsis disables the
added entry: renaming in GitLab can neither take its role nor remove it, and
nobody can use it until an administrator checked it. The audit log records
that as disabled by Scanopsis, with the reason, which names the GitLab user
whose sign-in caused it, and the Users page shows both with that username. Once the name belongs to the person you meant, enable the
entry; delete it if it is no longer wanted.

An entry that is still waiting can be made admin or viewer, disabled, enabled
and deleted. It has no two-factor setup yet. A disabled entry keeps waiting:
a sign-in with its username is refused as disabled, and the entry is tied to
nobody until you enable it. If you later change the GitLab URL, waiting
entries no longer match anyone: add those people again.

### GitLab sign-up

The switch **GitLab sign-up** (`auth.gitlab_signup_enabled`) in **Settings**,
section **Sign-in**, decides whether GitLab users who were not added get a
Viewer account at the first sign-in. It is off on a new installation. You can
also seed it with `SCANOPSIS_GITLAB_SIGNUP_ENABLED=true` while it has no saved
value.

Before this switch existed, every GitLab user who could sign in got a Viewer
account. Installations upgraded from an earlier version that had GitLab
sign-in set up keep that: the upgrade saves the switch on, and the Settings
page shows it as saved by Scanopsis (The server itself). Turn it off to let in
only the people you add. A change applies to the next sign-in, without a
restart, and does not touch accounts that already exist. Local accounts never
sign themselves up: an administrator creates them on the **Users** page or with
[`create-user`](../operations.md#create-a-local-account).

## What happens at sign-in

- Every user enrols two-factor authentication in Scanopsis, GitLab users too.
  Scanopsis does not rely on the two-factor authentication of GitLab. Until a
  user finishes the enrolment, the application answers "Set up two-factor
  authentication to continue."
- To make someone an administrator, open **Users** and choose **Admin** in the
  role list next to them, or **Make admin** in their actions menu.
- A user who loses their phone needs an administrator to select **Reset
  two-factor** in their actions menu on the **Users** page, or to run the `reset-2fa` command
  described in [operations](../operations.md).
- Ten wrong two-factor codes in a row lock the second factor, and Scanopsis
  signs the user out everywhere. The user sees "Too many wrong codes. Ask an
  administrator to reset two-factor authentication." Even the right code is
  refused until an administrator resets it.

## Choose who may sign in

The setting `gitlab.allowed_groups` limits sign-in to members of some GitLab
groups. The rules:

- **Empty list:** every GitLab user can sign in. Do not leave it empty on a
  GitLab that is open to the public, such as `gitlab.com`.
- **Full paths:** write each group by its full path, as in the group's URL:
  `platform` for a top-level group, `security/appsec` for a subgroup. No leading
  or trailing `/`, no spaces.
- **Subgroups count:** a user may sign in if they belong to at least one listed
  group. An entry matches the group and every group below it. `platform` matches
  `platform` and `platform/payments`. `security/appsec` matches
  `security/appsec` and its subgroups, but not `security`.
- **Inherited membership counts:** Scanopsis reads the groups from the GitLab
  userinfo endpoint, which lists the groups a user belongs to directly or
  through a parent group.
- **Case matters:** GitLab ignores case in paths, but reports each path in the
  case it was created with, and Scanopsis compares that text. Copy the path from
  GitLab: the entry `Platform` does not match the group `platform`.
- **Checked at sign-in only:** changing the list does not end existing sessions.
  To make someone pass the check again now, select **Disable user** and then
  **Enable user** in their actions menu on the **Users** page. Disabling signs the user out everywhere.
- **No fallback:** if GitLab cannot return the groups, sign-in fails with
  `login_failed`. It never lets the user in by default.

## Turn GitLab sign-in off

To pause GitLab sign-in, or to stop it for good, use the switch instead of
deleting the application settings:

1. Open **Settings**, section **Sign-in**, and turn **GitLab accounts** off.
   The page warns: "Make sure an administrator can sign in with a local
   account before you turn GitLab sign-in off."
2. Select **Save changes**.

What happens:

- New GitLab sign-ins are refused at once. The sign-in page no longer shows
  **Sign in with GitLab**, and `/api/v1/auth/methods` shows `"gitlab":false`.
- Someone who started a GitLab sign-in just before comes back from GitLab to
  the sign-in page, which says "GitLab sign-in is turned off. Use a local
  account instead."
- People already signed in with GitLab stay signed in until their session
  ends. To sign someone out now, select **Disable user** in their actions menu
  on the **Users** page.
- The GitLab URL, the Application ID and the secret stay saved, so turning the
  switch on again is all it takes to bring GitLab sign-in back. The GitLab URL
  keeps verifying CI job tokens, so scan uploads keep working.

Scanopsis refuses the change, and saves nothing, in two cases:

- Local sign-in is off. Local accounts and GitLab sign-in can never both be
  off. The message is "GitLab sign-in can be turned off only while local
  sign-in is on."
- No enabled administrator has a local account, so nobody could manage
  Scanopsis afterwards. The message is "No administrator could sign in
  afterwards. Make a local account an administrator first." The same check
  runs when you clear the GitLab URL, the Application ID or the secret while
  GitLab sign-in is working.

The check does not look at two-factor authentication: make sure the local
administrator can still sign in, phone included. Turning local accounts off
works the other way round and needs an administrator who signs in with GitLab.

The administrator check runs only on the Settings page, not at start. If
GitLab sign-in is off and only GitLab users are administrators, see [turn
GitLab sign-in on again](../operations.md#turn-gitlab-sign-in-on-again).

## Troubleshooting

When a sign-in fails, Scanopsis sends the browser back to the sign-in page with
an error code, and the page shows a message. Scanopsis also writes one log line
with the reason and the technical error. With the Docker Compose deployment:

```sh
docker compose logs scanopsis | grep "sign-in failed"
```

A line looks like this:

```json
{"time":"2026-11-22T17:15:07.403465+06:00","level":"WARN","msg":"GitLab sign-in failed","reason":"group_not_allowed","error":"user is in none of the allowed groups"}
```

### Error codes on the sign-in page

| Code | Message on the page | Cause | Fix |
| --- | --- | --- | --- |
| `access_denied` | You cancelled the sign-in on GitLab. | The user selected **Deny** on the GitLab authorization page, or GitLab refused the request. | Sign in again and select **Authorize**. If the user did not deny, check in GitLab that the application still exists. |
| `group_not_allowed` | Your GitLab account is not in a group that may use Scanopsis. Ask an administrator to add your group. | The user is in none of the allowed groups. | Check in GitLab that the user is a member of a listed group, directly or through a parent group. Check that the entry is the full path, with the same upper and lower case. Then ask the user to sign in again. |
| `account_disabled` | Your account is disabled. Ask an administrator to enable it. | An administrator disabled the account in Scanopsis. | Select **Enable user** in the user's actions menu on the **Users** page, if they should have access. |
| `login_expired` | The sign-in took too long or was started in another tab. Try again. | The browser did not send back the sign-in cookie, more than 10 minutes passed, or the user started a second sign-in in another tab. | Start again from the Scanopsis sign-in page. Open Scanopsis with exactly the host name in `SCANOPSIS_PUBLIC_URL`: another name, such as an IP address or a short name, loses the cookie. Check that the reverse proxy passes `Set-Cookie` headers. |
| `not_added` | Your GitLab account has not been added to Scanopsis. Ask an administrator to add you. | No administrator added this GitLab user, and **GitLab sign-up** is off. An entry added for another spelling, or through another GitLab URL, does not match. | Add the user on the **Users** page by the GitLab username they sign in with, or turn **GitLab sign-up** on, see [who gets an account](#who-gets-an-account). Then ask them to sign in again. |
| `not_enabled` | GitLab sign-in is turned off. Use a local account instead. | GitLab sign-in is off or not fully set up, for example because an administrator turned **GitLab accounts** off during the sign-in. | Sign in with a local account, or turn GitLab sign-in on, see [Step 3](#step-3-turn-gitlab-sign-in-on). |
| `login_failed` | Sign-in with GitLab failed. Try again, and contact an administrator if it keeps failing. | Any other failure, for example a wrong application secret, GitLab unreachable during the exchange, an untrusted certificate or a wrong clock. | Read the `error` field of the log line and find it in the next table. |

### Other problems

| Symptom | Cause | Fix |
| --- | --- | --- |
| The browser shows `{"error":{"code":"gitlab_unavailable","message":"GitLab could not be reached. Try again in a few seconds, or sign in as the local administrator."}}` | Scanopsis could not read `<GitLab URL>/.well-known/openid-configuration`. The log line `GitLab discovery failed` gives the reason, such as `no such host`, `connection refused` or a certificate error. | Check `gitlab.url` in Settings, and DNS, routing and firewalls between Scanopsis and GitLab. After a failure Scanopsis waits 10 seconds before it tries again, so wait a moment. Local sign-in still works. |
| GitLab shows an error about the redirect URI before the sign-in. | The redirect URI of the GitLab application is not exactly `<SCANOPSIS_PUBLIC_URL>/api/v1/auth/gitlab/callback`. | Edit the application in GitLab. If you changed `SCANOPSIS_PUBLIC_URL`, change the redirect URI too. |
| `login_failed`, and the log says `token exchange: oauth2: "invalid_client"` | GitLab rejected the application ID or the secret. | Enter both again in Settings. Renew the secret in GitLab if you no longer have it. |
| `login_failed`, and the log contains `x509: certificate signed by unknown authority`, also in `GitLab discovery failed` | Scanopsis does not trust the certificate authority of your GitLab. | Give Scanopsis the CA certificate with `SCANOPSIS_CA_FILE`, see [configuration](../configuration.md). |
| `login_failed`, and the log says `ID token:` followed by a message such as `token is expired` | The clocks of Scanopsis and GitLab differ too much. The ID token lives only a short time. | Synchronise both hosts with a time service such as chrony or systemd-timesyncd. Compare `date -u` on both. |
| `login_failed`, and the log says `userinfo:` | Allowed groups are set, and Scanopsis could not read the groups from GitLab. | Check that GitLab is reachable and that the application has the scopes `openid`, `profile` and `email`. The rest of the `error` field has GitLab's answer. |
| No **Sign in with GitLab** button. | GitLab sign-in is not fully configured, or **GitLab accounts** is off. | Set the URL, the application ID and the secret, and turn **GitLab accounts** on. `curl -s <public URL>/api/v1/auth/methods` must show `"gitlab":true`. |
| A new user sees "Set up two-factor authentication to continue." | This is expected: every user enrols. | Ask the user to finish the enrolment. |

---

[Back to the README](../../README.md) · [All guides](../../README.md#documentation) · Found a mistake? [Open an issue](https://github.com/siyamsarker/scanopsis/issues)
