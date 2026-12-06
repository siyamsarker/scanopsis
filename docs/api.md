# Scanopsis API reference

Look up any endpoint of the HTTP API: what it takes, what it returns and how
it is authenticated.

**Audience:** Developers · **Back to:** [README](../README.md) · [All guides](../README.md#documentation)

---

<!-- Generated from api/openapi.yaml by `make generate`. Do not edit by hand. -->

This page is generated from the OpenAPI document `api/openapi.yaml`, the
contract of the API. To change it, change that file and run `make generate`.
Version of the OpenAPI document: 0.7.1.

JSON API of Scanopsis. Most endpoints require a signed-in session (a session cookie); each endpoint states how it is authenticated: a session, an administrator session, a GitLab CI/CD ID token (the Trivy upload), a signed webhook (SonarQube) or none (setup, version, health). State-changing requests from browsers must be same-origin (checked with the Sec-Fetch-Site and Origin headers).

The server serves a limited number of API requests at a time, as many as it has database connections. When all are busy a request waits a few seconds and is then answered `503` with the code `busy` and a `Retry-After` header (seconds). Nothing was done: retry the request. One client address may hold at most a quarter of the slots, so one client cannot use them all. The probes, the web interface, the Trivy upload, the backup download and the parts of backup uploads are not counted. The parts of backup uploads have a limit of their own: at most 4 at once, 2 from one client address.

While a backup is being restored, every API request except GET /api/v1/version and GET /api/v1/restore/status is answered `503` with the code `restoring` and `Retry-After: 30`. The probes and the web interface keep working.

## Authentication

Each endpoint says how it is authenticated:

| Label | What you send |
|---|---|
| None | Nothing. |
| Session | The session cookie of a finished sign-in: password or GitLab, then the two-factor code. |
| Session, admin | The same, for a user with the admin role. |
| CI ID token | A GitLab CI/CD ID token, in `Authorization: Bearer <token>`. |
| HMAC signature | The HMAC-SHA256 signature of the body, in a request header. |

An endpoint that needs a session answers `401` without one. It answers `403`
while the session still has to pass two-factor authentication or change its
password, and when an admin endpoint is called without the admin role.

## Endpoints

### `GET /api/v1/admin/audit`

Audit log, newest first (admin only).

- Operation ID: `listAuditEvents`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `action` | query | no | string (maxLength 100) | Exact action, for example login.failed. |
| `actor` | query | no | string (maxLength 200) | Substring of the actor, case-insensitive. |
| `before` | query | no | integer (int64, minimum 1) | Return events with an id lower than this value. |
| `limit` | query | no | integer (minimum 1, maximum 200, default 50) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | One page of events. | `application/json` [AuditPage](#auditpage) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/admin/backup-uploads`

Start uploading a backup file (admin only).

Send the file in parts with PUT, then complete the upload. At most two uploads may be open at once; one without a part for an hour is dropped. When two are open, a new upload takes the place of the one that has gone longest without a part, if that is more than 10 minutes. The file must fit the free space of the backup folder less 512 MiB and less what other open uploads still need.

- Operation ID: `startBackupUpload`
- Authentication: Session, admin

Request body (required):

- `application/json`: [UploadStart](#uploadstart)

Responses:

| Status | Description | Body |
|---|---|---|
| 201 | The upload is open. | `application/json` [UploadStatus](#uploadstatus) |
| 400 | Invalid file name or size (code invalid_request). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 409 | Two uploads are open already and none can make room yet (code too_many_uploads); the message says where to cancel one (the uploads field of the backup list) and when one can make room: an upload that receives nothing for 10 minutes makes room, one being checked when its check has finished. | `application/json` [Error](#error) |
| 503 | The backup folder cannot be used (code folder_unavailable), the server is busy (code busy) or a backup is being restored (code restoring). | `application/json` [Error](#error) |
| 507 | Not enough free space (code no_space; the message gives the numbers). | `application/json` [Error](#error) |

### `GET /api/v1/admin/backup-uploads/{id}`

How much of an upload the server has, or the outcome of its check (admin only).

After a dropped connection, ask this and send the next part from `received`. After the upload was completed, `state` is `checking` until the check ends, then `ready` with `backup` or `refused` with `reason`; the outcome can be asked for up to a day after the check.

- Operation ID: `getBackupUpload`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | string | Id of an open upload. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The upload. | `application/json` [UploadStatus](#uploadstatus) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No upload with this id is open or was checked in the last day (code not_found). | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `PUT /api/v1/admin/backup-uploads/{id}`

Send one part of an upload (admin only).

The body is the raw bytes of the file from `offset`, at most `chunk_size` (8 MiB) of them. `offset` must equal `received`. A part may take up to 5 minutes to arrive. A part that fails (a dropped connection, a timeout) is not kept: send it again from the same offset. Not counted by the general concurrency limit: at most 4 parts are received at once, 2 from one client address.

- Operation ID: `putBackupUploadChunk`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | string | Id of an open upload. |
| `offset` | query | yes | integer (int64, minimum 0) | Where the part starts in the file; must equal `received`. |

Request body (required):

- `application/octet-stream`: string (binary)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The part was stored. | `application/json` [UploadStatus](#uploadstatus) |
| 400 | Invalid offset, a part past the size given at the start, or a part that was cut off (code invalid_request). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No upload with this id is open (code not_found). | `application/json` [Error](#error) |
| 408 | The part did not arrive within 5 minutes (code request_timeout). | `application/json` [Error](#error) |
| 409 | offset is not where the received data ends (code offset_mismatch; `received` gives it), or another part is still being received or the file is being checked (code upload_busy), or the upload was cancelled (code upload_cancelled). | `application/json` [UploadError](#uploaderror) |
| 413 | The part is larger than chunk_size (code payload_too_large). | `application/json` [Error](#error) |
| 503 | Too many parts are being received (code busy; Retry-After gives seconds) or a backup is being restored (code restoring). | `application/json` [Error](#error) |
| 507 | The backup folder is full (code no_space). | `application/json` [Error](#error) |

### `DELETE /api/v1/admin/backup-uploads/{id}`

Cancel an upload and delete what was received (admin only).

A check in progress is stopped and the file deleted.

- Operation ID: `cancelBackupUpload`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | string | Id of an open upload. |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Cancelled. | none |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No upload with this id is open (code not_found). | `application/json` [Error](#error) |
| 409 | A part is still being received (code upload_busy); try again in a moment. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/admin/backup-uploads/{id}/complete`

Check a fully received upload and add it to the backups (admin only).

Starts the check of the whole file (manifest, checksums and signature) in the background, one check at a time, and answers `202` with the state `checking`; reading a large file takes longer than a proxy waits for an answer. Ask GET /api/v1/admin/backup-uploads/{id} every few seconds for the outcome. A file that passes joins the list as a backup of kind uploaded, with its original name (state `ready`, `backup` describes it); audited as backup.uploaded. A file that fails is deleted (state `refused`, `reason` gives the code, such as invalid_backup, key_mismatch or newer_schema, and a message that says why). Completing again answers `202` while the check runs and `200` with the outcome after it. The body may be empty.

- Operation ID: `completeBackupUpload`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | string | Id of an open upload. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The check has ended; `state` is ready or refused. | `application/json` [UploadStatus](#uploadstatus) |
| 202 | The file is being checked. | `application/json` [UploadStatus](#uploadstatus) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No upload with this id is open or was checked in the last day (code not_found). | `application/json` [Error](#error) |
| 409 | Not all of the file was received (code upload_incomplete; `received` gives how much), or a part is still being received (code upload_busy). | `application/json` [UploadError](#uploaderror) |
| 503 | The backup folder cannot be used (code folder_unavailable), the server is busy (code busy), shutting down (code unavailable) or restoring a backup (code restoring). | `application/json` [Error](#error) |

### `GET /api/v1/admin/backups`

List the backups, the current or last job, the backup schedule's last run and the folder (admin only).

The files in the backup folder are the source of truth: the list is read from the folder, newest first. A file whose manifest cannot be read is listed with `readable` false so it can be deleted; one made by a newer version of Scanopsis has `newer_version` true. When the folder cannot be used, `folder.ok` is false and `folder.error` says why and how to fix it. Whether the folder can be written is checked again at most every few seconds, so a folder that stops being writable while the server runs shows here too; a folder that cannot be read gives an empty list.

- Operation ID: `listBackups`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Backups and status. | `application/json` [BackupList](#backuplist) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/admin/backups`

Start a manual backup (admin only).

The backup runs in the background; follow it with `job` in the list. Audited as backup.created when it is written, or backup.failed.

- Operation ID: `createBackup`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 202 | The backup started. | `application/json` [JobStatus](#jobstatus) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 409 | A backup or restore is already running (code busy). | `application/json` [Error](#error) |
| 503 | The backup folder cannot be used (code folder_unavailable; the message says why and how to fix it), the server is busy (code busy) or a backup is being restored (code restoring). | `application/json` [Error](#error) |
| 507 | The backup folder has too little free space for a backup of the database and 512 MiB to spare (code no_space; the message gives both numbers). | `application/json` [Error](#error) |

### `POST /api/v1/admin/backups/schedule-status/dismiss`

Dismiss the failure of the last scheduled backup (admin only).

Hides the banner about a failed scheduled backup: the list then shows `schedule.dismissed` true. The next scheduled run replaces the status, so a new failure shows again. Audited as backup.schedule_alert_dismissed with the time and the error of the failed run; nothing happens, and nothing is audited, when there is no failure to dismiss.

- Operation ID: `dismissBackupScheduleAlert`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Dismissed, or nothing to dismiss. | none |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `DELETE /api/v1/admin/backups/{name}`

Delete a backup (admin only).

Audited as backup.deleted with the name and size.

- Operation ID: `deleteBackup`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `name` | path | yes | string | File name of a backup, as listed. |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Deleted. | none |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No backup with this name (code not_found). | `application/json` [Error](#error) |
| 409 | The backup is being restored (code in_use). | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/admin/backups/{name}/download`

Download a backup file (admin only).

Sends the file as `application/gzip` with `Content-Disposition: attachment`, `Content-Length` and range support: a `Range` request resumes an interrupted download (206). The download may take as long as the client keeps reading; it is cut off only after 60 seconds without progress. Not counted by the concurrency limit. Every GET that sends content (200 or 206) is audited as backup.downloaded with the name, the size and the first and last byte sent (for several ranges, the span and their number); HEAD, 304 and 416 are not.

- Operation ID: `downloadBackup`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `Range` | header | no | string | A byte range, for example bytes=1048576- to resume. |
| `name` | path | yes | string | File name of a backup, as listed. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The whole file. | `application/gzip` string (binary) |
| 206 | The requested range. | `application/gzip` string (binary) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No backup with this name (code not_found). | `application/json` [Error](#error) |
| 416 | The range is outside the file. | none |
| 503 | A backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/admin/backups/{name}/preview`

Check a backup in full and tell what restoring it would do (admin only).

Reads the whole file and checks its checksums and signature, as a restore does before it changes anything. That takes long for a large backup, so it runs in the background, one check at a time: the answer is `202` with the state `checking` until the preview is ready, then `200` with the preview. Ask again every few seconds. The preview is kept for an hour while the file and the retention period stay the same. A backup made by a newer version or with another secret key is described from its manifest with `schema_ok` or `key_matches` false. `scans_removed_by_retention` is how many of the backup's scans the next data clean-up deletes under the retention period the restored installation will have.

- Operation ID: `previewRestore`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `name` | path | yes | string | File name of a backup, as listed. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The preview. | `application/json` [RestorePreview](#restorepreview) |
| 202 | The backup is being checked; ask again. | `application/json` [BackupCheck](#backupcheck) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No backup with this name (code not_found). | `application/json` [Error](#error) |
| 422 | The file is damaged, not a Scanopsis backup, of an unknown format or not signed by this installation's key (code invalid_backup; the message says why). | `application/json` [Error](#error) |
| 503 | The server is busy (code busy), shutting down (code unavailable) or restoring a backup (code restoring). | `application/json` [Error](#error) |

### `POST /api/v1/admin/backups/{name}/restore`

Replace all data with a backup (admin only).

Needs the phrase RESTORE and a current two-factor code of the administrator. The restore runs in the background: it checks the whole file, then, unless `skip_safety_backup` is true, takes a backup of the current data (kind before-restore), then replaces the data in one database transaction; while it replaces the data, the API answers 503 with the code restoring. Every session ends, this one too. The backup schedule and keep-days of this server are kept. Follow it with GET /api/v1/restore/status. Everything that can refuse the restore (a running job, the backup, the phrase) is checked before the two-factor code, so a refused restore does not use up a code. Restore mode starts once the whole file was checked, when the data is replaced.

- Operation ID: `restoreBackup`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `name` | path | yes | string | File name of a backup, as listed. |

Request body (required):

- `application/json`: [RestoreRequest](#restorerequest)

Responses:

| Status | Description | Body |
|---|---|---|
| 202 | The restore started. | `application/json` [JobStatus](#jobstatus) |
| 400 | Malformed body (code invalid_request). | `application/json` [Error](#error) |
| 401 | No valid session, or too many wrong two-factor codes ended it (code unauthenticated); sign in again. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No backup with this name (code not_found). | `application/json` [Error](#error) |
| 409 | A job is running (code busy), or the backup was made with another secret key (code key_mismatch) or by a newer version (code newer_schema); the message says what to do. | `application/json` [Error](#error) |
| 422 | confirm is not RESTORE (code confirmation_required), the two-factor code is missing, wrong or used (code invalid_code), or the file cannot be read as a backup (code invalid_backup). | `application/json` [Error](#error) |
| 429 | Too many code attempts (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy), restoring a backup (code restoring), or waits for a restart after a restore or shuts down (code unavailable). | `application/json` [Error](#error) |

### `GET /api/v1/admin/integrations/sonarqube`

Health of the SonarQube integration (admin only).

- Operation ID: `getSonarIntegration`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Status. | `application/json` [SonarIntegration](#sonarintegration) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/admin/integrations/trivy`

Health of scan ingestion (admin only).

- Operation ID: `getTrivyIntegration`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Status. | `application/json` [TrivyIntegration](#trivyintegration) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/auth/gitlab/callback`

GitLab redirect target. Completes sign-in.

On success, sets the session cookie and redirects to return_to. On failure, redirects to /login?error=<code> where code is one of access_denied, account_disabled, group_not_allowed, login_expired, login_failed, not_added when no administrator added the GitLab user and GitLab sign-up is off, or not_enabled when GitLab sign-in is turned off or not configured. At the first sign-in, a GitLab user an administrator added by username (in any letter case, on the same GitLab instance) is tied to that account for good and gets the role the administrator chose. Any other GitLab user gets a viewer account while GitLab sign-up (auth.gitlab_signup_enabled) is on, and is refused otherwise.

- Operation ID: `gitlabCallback`
- Authentication: None

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `code` | query | no | string |  |
| `error` | query | no | string |  |
| `state` | query | no | string |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 302 | Redirect to the application or to the sign-in page with an error code. | none |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/auth/gitlab/login`

Start GitLab sign-in.

Redirects the browser to GitLab (authorization code flow with PKCE, state and nonce). return_to must be a local path. It is cleaned (dot segments and repeated slashes resolved) and then checked: a backslash or a control character anywhere, raw or percent-encoded, or a result that does not start with exactly one "/" is replaced by "/". Only the path and the query are kept.

- Operation ID: `gitlabLogin`
- Authentication: None

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `return_to` | query | no | string |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 302 | Redirect to the GitLab authorization endpoint, or to /login?error=not_enabled when GitLab sign-in is turned off or not configured. | none |
| 503 | GitLab could not be reached, or the server is busy (code busy; Retry-After gives seconds). | `application/json` [Error](#error) |

### `POST /api/v1/auth/local/login`

Sign in as the local administrator.

- Operation ID: `localLogin`
- Authentication: None

Request body (required):

- `application/json`: [LocalLoginRequest](#localloginrequest)

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Signed in. The session cookie is set. | none |
| 400 | Malformed request. | `application/json` [Error](#error) |
| 401 | Wrong username or password. | `application/json` [Error](#error) |
| 403 | The password is right, but an administrator disabled the account (code account_disabled). | `application/json` [Error](#error) |
| 404 | Local sign-in is disabled. | `application/json` [Error](#error) |
| 429 | Too many attempts from this network or for this username. Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is busy: no slot became free within a few seconds (code busy; Retry-After gives seconds), or it is busy hashing other passwords and the request ended while waiting. Try again. | `application/json` [Error](#error) |

### `POST /api/v1/auth/logout`

- Operation ID: `logout`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Signed out. The session is deleted and the cookie cleared. | none |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/auth/methods`

Sign-in methods enabled on this server.

- Operation ID: `getAuthMethods`
- Authentication: None

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Enabled methods. | `application/json` [AuthMethods](#authmethods) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/auth/mfa/enrollment`

Start TOTP enrolment and get the secret to add to an authenticator app.

Allowed for a session whose user has not enrolled (first sign-in or after a reset). Calling it again replaces the pending secret.

- Operation ID: `startMFAEnrollment`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Pending enrolment. | `application/json` [MFAEnrollment](#mfaenrollment) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 409 | Already enrolled (code mfa_already_enrolled). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/auth/mfa/enrollment/confirm`

Confirm enrolment with a code from the app and receive recovery codes.

- Operation ID: `confirmMFAEnrollment`
- Authentication: Session

Request body (required):

- `application/json`: [MFACode](#mfacode)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Enrolled. The recovery codes are shown only this once; the session is fully usable. | `application/json` [RecoveryCodes](#recoverycodes) |
| 400 | Malformed request. | `application/json` [Error](#error) |
| 401 | Wrong code (code invalid_code), or no session. | `application/json` [Error](#error) |
| 409 | No pending enrolment (code mfa_enrollment_not_started) or already enrolled. | `application/json` [Error](#error) |
| 429 | Too many attempts. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/auth/mfa/verify`

Complete sign-in with a TOTP code or a recovery code.

Allowed for a session that has passed the first factor and whose user has enrolled.

- Operation ID: `verifyMFA`
- Authentication: Session

Request body (required):

- `application/json`: [MFACode](#mfacode)

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Second factor accepted; the session is fully usable. | none |
| 400 | Malformed request. | `application/json` [Error](#error) |
| 401 | Wrong or reused code (code invalid_code), or no session. | `application/json` [Error](#error) |
| 409 | Two-factor authentication is not enrolled yet (code mfa_enrollment_required). | `application/json` [Error](#error) |
| 423 | Ten wrong codes in a row locked two-factor sign-in for this user (code mfa_locked). Every code is refused until an administrator resets two-factor authentication or the password; the user's sessions were ended. | `application/json` [Error](#error) |
| 429 | Too many attempts. Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/hooks/sonarqube`

SonarQube webhook target.

Verified with the X-Sonar-Webhook-HMAC-SHA256 header (hex HMAC-SHA256 of the raw body with the webhook secret). Deliveries are deduplicated by taskId. The analysis is then read from the SonarQube Web API.

- Operation ID: `sonarWebhook`
- Authentication: HMAC signature (`X-Sonar-Webhook-HMAC-SHA256` header)

Request body (required):

- `application/json`: object

Responses:

| Status | Description | Body |
|---|---|---|
| 202 | Accepted (also for a duplicate delivery). | none |
| 400 | Malformed payload (code invalid_payload). | `application/json` [Error](#error) |
| 401 | Missing or wrong signature (code invalid_signature). | `application/json` [Error](#error) |
| 413 | Payload too large. | `application/json` [Error](#error) |
| 503 | SonarQube integration not configured (code sonar_not_configured), or the server is busy (code busy; Retry-After gives seconds). | `application/json` [Error](#error) |

### `POST /api/v1/ingest/trivy`

Upload one Trivy JSON report from a GitLab CI job.

Authenticated with the job's GitLab CI/CD ID token (`Authorization: Bearer <token>`), whose audience must be the Scanopsis public URL. The project, pipeline, job, ref and commit come from the verified token, never from the report. The body is the raw report (`Content-Type: application/json`), optionally gzip-compressed (`Content-Encoding: gzip`). A repeated upload for the same job, artifact name (as the report gives it) and kind replaces the earlier one. The newest scan of an artifact on a ref is its current state, whatever job uploaded it. Rejections are written to the audit log, except requests limited per client address (429, code too_many_requests), and at most a bounded number per client address for rejections before the namespace and protected-ref checks and for the per-project limits. A job stores at most 50 different artifacts (artifact name and kind); a project may upload 100 reports at once and then one every 10 seconds. The body must arrive within 5 minutes of the upload being accepted.

- Operation ID: `ingestTrivy`
- Authentication: CI ID token

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `artifact` | query | no | string (minLength 1, maxLength 200) | Names the artifact for this upload instead of the report, to keep apart variants that Scanopsis would otherwise treat as one, such as the builds of one release for two platforms that are tagged apart (web-frontend:4-amd64 and web-frontend:4-arm64, uploaded as web-frontend-amd64 and web-frontend-arm64). Uploads of the same reported name from one job replace each other, whatever this value is: scan variants of one name in separate jobs. Without it the artifact is the image name without its tag and digest (every tag of an image is the same artifact), and for secret-fs the scanned folder, with the runner's build folder of the project read as `.` and a folder inside it as its path in the repository (services/api). 1 to 200 printable characters: no control characters, no non-ASCII spaces (only the plain space is allowed), and not only spaces. |
| `kind` | query | no | string (one of `image`, `secret-fs`, default image) | image (default) for `trivy image`, secret-fs for `trivy fs --scanners secret`. |
| `sonar_key` | query | no | string (minLength 1, maxLength 400) | The SonarQube project key of this project (the `sonar.projectKey` the scanner uses), so that the service is linked to its SonarQube project without an administrator's step. The CI ID token proves which GitLab project uploads, not that it owns the key, so SonarQube must confirm it: the key is set only when a SonarQube analysis of the key that names this GitLab project in `sonar.analysis.gitlabProjectId` was delivered by the webhook in the last 7 days, which only a SonarQube user who may run analyses of the project can cause. When the service has no SonarQube key, no other service (archived ones included) has this one and such an analysis arrived, the key is set in the same transaction as the scan, recorded as `service.updated` by `ci:<project path>` with the pipeline and job, the analyses of the key that name this project and arrived in the last 7 days are linked, the newest analysis is read from SonarQube at once, and `sonar_key_ignored` is null. Without such an analysis the declaration is kept on the service (recorded once as `service.updated`), `sonar_key_ignored` is `sonar_key_pending`, and the key is set when the webhook delivers an analysis of the key that names this project, provided the service still has no key and no other service took the key; until then no analysis of another key is linked to the service by the scanner properties. When the service has this key already, nothing changes and `sonar_key_ignored` is null. When the service has another key (`service_has_other_key`) or another service has this one (`key_linked_to_other_service`), nothing changes, and the event is recorded as `ingest.sonar_key_ignored` and logged as a warning. The scan is stored and answered 201 in every case. An upload that gives this parameter never links the service by the `sonar.analysis.gitlabProjectId` and `sonar.analysis.pipelineId` scanner properties alone: the declared key wins. SonarQube's rule for project keys: 1 to 400 characters, only ASCII letters, digits, `-`, `_`, `.` and `:`, and at least one character that is not a digit. |

Request body (required):

- `application/json`: object

Responses:

| Status | Description | Body |
|---|---|---|
| 201 | Stored. | `application/json` [IngestResult](#ingestresult) |
| 400 | Malformed body or gzip stream (code invalid_report), or an unknown kind, an invalid artifact or an invalid sonar_key (code invalid_parameter). | `application/json` [Error](#error) |
| 401 | Missing or invalid ID token (code invalid_token; the message names the failed check). | `application/json` [Error](#error) |
| 403 | Project namespace not allowed (code namespace_not_allowed) or ref not protected (code ref_not_protected). | `application/json` [Error](#error) |
| 408 | The body did not arrive within the read deadline of 5 minutes (code request_timeout). The connection is closed. Retry the upload. | `application/json` [Error](#error) |
| 409 | The project's service is archived (code service_archived), or its path belongs to another service (code service_conflict). | `application/json` [Error](#error) |
| 413 | Report larger than the limit or with too many findings (code report_too_large). | `application/json` [Error](#error) |
| 415 | Unsupported content type or encoding (code unsupported_media_type). | `application/json` [Error](#error) |
| 422 | Not a Trivy JSON report, or an unsupported schema version (code not_a_trivy_report). | `application/json` [Error](#error) |
| 429 | Too many uploads from this address (code too_many_requests), too many from the project (code project_rate_limited), or the job already stored 50 different artifacts (code job_artifact_limit; its Retry-After is an hour, because waiting does not help that job). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The GitLab URL is not configured (code ingest_not_configured), GitLab's signing keys could not be fetched (code gitlab_unavailable), no memory was free for the upload within 30 seconds or the request ended while waiting (code busy; Retry-After gives seconds), or the database could not be reached (code unavailable; the report was not stored; Retry-After gives seconds). | `application/json` [Error](#error) |

### `GET /api/v1/me`

The signed-in user and the state of the session.

Also answers for a session that still has to complete two-factor authentication or a password change, so the web interface can guide the user. Every other endpoint that needs a session answers 403 with code mfa_required, mfa_enrollment_required or password_change_required until the session is complete.

- Operation ID: `getMe`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Current user. | `application/json` [Me](#me) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/me/password`

Change the password of the signed-in local user.

Required after a password reset, and for a new local account, whose password is temporary; the Account page also offers it at any time. Allowed for a session whose second factor is verified. Other sessions of the user are signed out.

- Operation ID: `changePassword`
- Authentication: Session

Request body (required):

- `application/json`: [PasswordChange](#passwordchange)

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Password changed. | none |
| 400 | Invalid request or weak password (code weak_password). | `application/json` [Error](#error) |
| 401 | Wrong current password (code invalid_credentials), or no session. | `application/json` [Error](#error) |
| 403 | Not a local account (code not_local) or second factor not verified. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/me/sessions`

The signed-in user's sessions that are still valid, most recently used first.

Lists at most 200 sessions. The client address and the browser are as recorded when the session started; sessions started before they were recorded show empty strings.

- Operation ID: `listMySessions`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Sessions of the signed-in user. | `application/json` [SessionList](#sessionlist) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `DELETE /api/v1/me/sessions`

End every other session of the signed-in user.

The session making the request stays signed in. Recorded in the audit log as session.revoked when at least one session ended.

- Operation ID: `endOtherSessions`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | How many sessions ended. | `application/json` [SessionsEnded](#sessionsended) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `DELETE /api/v1/me/sessions/{id}`

End one other session of the signed-in user.

Recorded in the audit log as session.revoked. The current session ends with sign-out instead.

- Operation ID: `endMySession`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | The session ended. | none |
| 400 | Invalid id. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | The user has no other session with this id. | `application/json` [Error](#error) |
| 409 | This is the current session (code current_session). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/portfolio`

Current posture of every non-archived service.

- Operation ID: `getPortfolio`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Portfolio. | `application/json` [Portfolio](#portfolio) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/portfolio/history`

Recent pipelines of every service and the portfolio over the last week.

For sparklines and deltas, loaded after the portfolio. Each service lists the state of its dashboard ref after each of its latest 20 pipelines; days gives the state of the whole portfolio 7, 6, ... and 1 day ago. A state is the sum over every artifact and kind of its latest scan at that moment, the rule the portfolio counts follow, so the last point of a service equals its portfolio counts. The answer is computed at most once every 30 seconds and may be that far behind the latest upload; when nothing changed it is reused for up to 2 minutes. generated_at says when it was computed.

- Operation ID: `getPortfolioHistory`
- Authentication: Session

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Portfolio history. | `application/json` [PortfolioHistory](#portfoliohistory) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/restore/status`

State of the current or last restore. Answers during a restore.

Public, so the web interface can show progress while every other API request is answered 503 restoring. It names no backup, account or folder. The state is idle when the last job was not a restore. After a restore that needs a restart, the state is failed, `restart_required` is true and the message says to restart Scanopsis.

- Operation ID: `getRestoreStatus`
- Authentication: None

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The state. | `application/json` [RestoreStatus](#restorestatus) |

### `GET /api/v1/scans/{id}`

- Operation ID: `getScan`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Scan. | `application/json` [Scan](#scan) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/scans/{id}/diff`

Findings new and fixed since the previous scan of the same service, ref, artifact and kind, or since an earlier scan chosen with base.

- Operation ID: `getScanDiff`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `base` | query | no | integer (int64, minimum 1) | Compare with this scan instead of the previous one: any earlier scan of the same service, artifact and kind, on any ref (see listEarlierScans). |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Diff. | `application/json` [ScanDiff](#scandiff) |
| 400 | The base is not an earlier scan of the same service, artifact and kind (code invalid_parameter). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/scans/{id}/earlier`

Earlier scans of the same service, artifact and kind, newest first; the scans a diff can use as its base.

- Operation ID: `listEarlierScans`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `before` | query | no | integer (int64) | Return the scans that come after the scan with this id in newest-first order (by scan time, then id); use next_before from the previous page. |
| `limit` | query | no | integer (minimum 1, maximum 200, default 50) |  |
| `ref` | query | no | string | Only scans of this ref. Every ref when absent. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | One page of scans. | `application/json` [ScanPage](#scanpage) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/scans/{id}/secrets`

Secret findings of one scan, suppressed ones included. Matched values are never stored or returned.

- Operation ID: `listScanSecrets`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Secret findings ordered by severity, then id. Empty when the scan found none. | `application/json` [SecretFindingList](#secretfindinglist) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/search/vulnerabilities`

Every service and artifact whose current state contains a vulnerability ID, by default on the dashboard branch of each service and on protected refs.

- Operation ID: `searchVulnerabilities`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | query | yes | string (minLength 3, maxLength 100) |  |
| `scope` | query | no | string (one of `dashboard`, `all`, default dashboard) | Which refs are searched. dashboard (the default): for each service the ref its dashboards show (the branch an administrator chose, else the ref with the most recent scan) and every protected ref, that is every ref whose latest scan of an artifact was protected. all: every ref of every service, which reads far more data and is slower. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Matches. | `application/json` [VulnerabilitySearch](#vulnerabilitysearch) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services`

- Operation ID: `listServices`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `after` | query | no | integer (int64, minimum 0, default 0) |  |
| `archived` | query | no | boolean (default false) |  |
| `limit` | query | no | integer (minimum 1, maximum 500, default 100) |  |
| `q` | query | no | string (maxLength 200) | Substring of name or project path. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | One page of services ordered by id. | `application/json` [ServicePage](#servicepage) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/services`

Add a service by GitLab project path (admin only).

- Operation ID: `createService`
- Authentication: Session, admin

Request body (required):

- `application/json`: [ServiceCreate](#servicecreate)

Responses:

| Status | Description | Body |
|---|---|---|
| 201 | Created. | `application/json` [Service](#service) |
| 400 | Invalid request. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 409 | The project path or SonarQube key is already used (code conflict). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}`

- Operation ID: `getService`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Service. | `application/json` [Service](#service) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `PATCH /api/v1/services/{id}`

Rename, link a SonarQube project key, cancel a waiting key, choose the dashboard branch, or archive (admin only).

- Operation ID: `updateService`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Request body (required):

- `application/json`: [ServiceUpdate](#serviceupdate)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Updated. | `application/json` [Service](#service) |
| 400 | Invalid request, such as a sonar_key_declared other than null (code invalid_request). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 409 | The SonarQube key is already linked to another service (code conflict). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `DELETE /api/v1/services/{id}`

Delete a service and all its data (admin only).

- Operation ID: `deleteService`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Deleted. | none |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}/overview`

Current Trivy posture of a service for one ref.

- Operation ID: `getServiceOverview`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `ref` | query | no | string | Git ref. Defaults to the dashboard branch an administrator chose for the service, else the ref with the most recent scan. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Overview. | `application/json` [Overview](#overview) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}/scans`

Scans of a service, newest first.

- Operation ID: `listServiceScans`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `before` | query | no | integer (int64) | Return the scans that come after the scan with this id in newest-first order (by scan time, then id); use next_before from the previous page. |
| `limit` | query | no | integer (minimum 1, maximum 200, default 50) |  |
| `ref` | query | no | string | Git ref. Defaults to the dashboard branch an administrator chose for the service, else the ref with the most recent scan. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | One page of scans. | `application/json` [ScanPage](#scanpage) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}/secrets`

Secret findings in the current state of a ref. Matched values are never stored or returned.

- Operation ID: `listServiceSecrets`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `ref` | query | no | string | Git ref. Defaults to the dashboard branch an administrator chose for the service, else the ref with the most recent scan. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Secret findings. | `application/json` [SecretFindingList](#secretfindinglist) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}/sonar`

Latest SonarQube analysis of a service and its history.

- Operation ID: `getServiceSonar`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `limit` | query | no | integer (minimum 1, maximum 200, default 30) | Number of history entries. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | SonarQube data; latest is null when nothing was analysed yet. | `application/json` [ServiceSonar](#servicesonar) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}/trends`

Severity counts per scan over time, with what each scan changed.

- Operation ID: `getServiceTrends`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `all_refs` | query | no | boolean (default false) | Return the scans of every ref in the window, not only those of ref. ref and ref_source in the response still name the ref the dashboards show. The 300 scans listed at most are counted over every ref together. |
| `days` | query | no | integer (minimum 1, maximum 365, default 90) |  |
| `ref` | query | no | string | Git ref. Defaults to the dashboard branch an administrator chose for the service, else the ref with the most recent scan. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Trend points, oldest first: the newest 300 scans of the window at most. | `application/json` [Trends](#trends) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/services/{id}/vulnerabilities`

Vulnerabilities in the current state (latest scan per artifact) of a ref.

- Operation ID: `listServiceVulnerabilities`
- Authentication: Session

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |
| `after` | query | no | integer (int64, minimum 0, default 0) |  |
| `fixable` | query | no | boolean |  |
| `limit` | query | no | integer (minimum 1, maximum 500, default 100) |  |
| `q` | query | no | string (maxLength 200) | Substring of package name, vulnerability ID or title. |
| `ref` | query | no | string | Git ref. Defaults to the dashboard branch an administrator chose for the service, else the ref with the most recent scan. |
| `severity` | query | no | string | Comma-separated list. |
| `suppressed` | query | no | boolean (default false) | Include suppressed findings. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | One page ordered by id. | `application/json` [VulnerabilityPage](#vulnerabilitypage) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 404 | Not found. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/settings`

List all runtime settings (admin only). Secret values are never returned.

- Operation ID: `listSettings`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Settings. | `application/json` [SettingList](#settinglist) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `PATCH /api/v1/settings`

Change runtime settings (admin only). Changes apply immediately.

The body maps setting keys to new values. A null value resets the key to its environment or default value. All changes are validated together and applied atomically.

- Operation ID: `updateSettings`
- Authentication: Session, admin

Request body (required):

- `application/json`: [SettingUpdate](#settingupdate)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Settings after the change. | `application/json` [SettingList](#settinglist) |
| 400 | Validation failed (code invalid_settings); details name each key. | `application/json` [SettingsError](#settingserror) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/setup`

Whether the first-run setup is still required (no administrator exists).

- Operation ID: `getSetupStatus`
- Authentication: None

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Setup status. | `application/json` [SetupStatus](#setupstatus) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/setup`

Create the first administrator (local account) with the one-time setup token.

The token is printed to the server log at start while no administrator exists. On success the session cookie is set; the new administrator must enrol two-factor authentication before the session is fully usable.

- Operation ID: `completeSetup`
- Authentication: None

Request body (required):

- `application/json`: [SetupRequest](#setuprequest)

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Administrator created and signed in (two-factor enrolment pending). | none |
| 400 | Invalid request or password does not meet the rules (code invalid_request or weak_password). | `application/json` [Error](#error) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 409 | Setup is already complete (code setup_complete). | `application/json` [Error](#error) |
| 429 | Too many attempts. Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/setup/restore`

Restore an uploaded backup into a new installation.

Only while no administrator exists, with the setup token and the phrase RESTORE. No backup of the empty database is taken first, and the backup's own schedule settings are kept. The restore runs in the background; follow it with GET /api/v1/restore/status. Afterwards the administrators of the backup sign in, and the setup endpoints answer 409 setup_done.

- Operation ID: `restoreSetupBackup`
- Authentication: None

Request body (required):

- `application/json`: [SetupRestoreRequest](#setuprestorerequest)

Responses:

| Status | Description | Body |
|---|---|---|
| 202 | The restore started. | `application/json` [RestoreStatus](#restorestatus) |
| 400 | Malformed body (code invalid_request). | `application/json` [Error](#error) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 404 | No completed upload with this id (code not_found). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done), a job is running (code busy), or the backup was made with another secret key (code key_mismatch) or by a newer version (code newer_schema). | `application/json` [Error](#error) |
| 422 | confirm is not RESTORE (code confirmation_required). | `application/json` [Error](#error) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/setup/restore/token`

Check the setup token before a backup is uploaded.

Only while no administrator exists. Answers 204 when the token is right, so the setup screen can say so before a large file is sent. A wrong token counts as an attempt of the per-address limit, as on every setup route.

- Operation ID: `checkSetupRestoreToken`
- Authentication: None

Request body (required):

- `application/json`: [SetupTokenCheck](#setuptokencheck)

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | The token is right. | none |
| 400 | Malformed body (code invalid_request). | `application/json` [Error](#error) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done). | `application/json` [Error](#error) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/setup/restore/uploads`

Start uploading a backup on the setup screen of a new installation.

Only while no administrator exists, with the setup token; otherwise 409 setup_done. Works as POST /api/v1/admin/backup-uploads; the uploads of the setup screen are separate from those of the admin panel.

- Operation ID: `startSetupRestoreUpload`
- Authentication: None

Request body (required):

- `application/json`: [SetupUploadStart](#setupuploadstart)

Responses:

| Status | Description | Body |
|---|---|---|
| 201 | The upload is open. | `application/json` [UploadStatus](#uploadstatus) |
| 400 | Invalid request (code invalid_request). | `application/json` [Error](#error) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done), or two uploads are open already and none can make room yet (code too_many_uploads); the message says when one can: an upload that receives nothing for 10 minutes makes room, one being checked when its check has finished. | `application/json` [Error](#error) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The backup folder cannot be used (code folder_unavailable), the server is busy (code busy) or a backup is being restored (code restoring). | `application/json` [Error](#error) |
| 507 | Not enough free space (code no_space). | `application/json` [Error](#error) |

### `GET /api/v1/setup/restore/uploads/{id}`

How much of a setup upload the server has, or the outcome of its check.

Works as GET /api/v1/admin/backup-uploads/{id}; a `ready` upload carries `preview`, the preview of the restore, and `backup`. The setup token goes in the X-Setup-Token header.

- Operation ID: `getSetupRestoreUpload`
- Authentication: None

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `X-Setup-Token` | header | yes | string | The one-time setup token from the server log. |
| `id` | path | yes | string | Id of an open upload. |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The upload. | `application/json` [UploadStatus](#uploadstatus) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 404 | No upload with this id is open or was checked in the last day (code not_found). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done). | `application/json` [Error](#error) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `PUT /api/v1/setup/restore/uploads/{id}`

Send one part of a setup upload.

Works as PUT /api/v1/admin/backup-uploads/{id}; the setup token goes in the X-Setup-Token header.

- Operation ID: `putSetupRestoreUploadChunk`
- Authentication: None

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `X-Setup-Token` | header | yes | string | The one-time setup token from the server log. |
| `id` | path | yes | string | Id of an open upload. |
| `offset` | query | yes | integer (int64, minimum 0) | Where the part starts in the file; must equal `received`. |

Request body (required):

- `application/octet-stream`: string (binary)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The part was stored. | `application/json` [UploadStatus](#uploadstatus) |
| 400 | Invalid offset, a part past the size given at the start, or a part that was cut off (code invalid_request). | `application/json` [Error](#error) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 404 | No upload with this id is open (code not_found). | `application/json` [Error](#error) |
| 408 | The part did not arrive within 5 minutes (code request_timeout). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done), offset is not where the received data ends (code offset_mismatch; `received` gives it), or another part is still being received or the file is being checked (code upload_busy), or the upload was cancelled (code upload_cancelled). | `application/json` [UploadError](#uploaderror) |
| 413 | The part is larger than chunk_size (code payload_too_large). | `application/json` [Error](#error) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | Too many parts are being received (code busy; Retry-After gives seconds) or a backup is being restored (code restoring). | `application/json` [Error](#error) |
| 507 | The backup folder is full (code no_space). | `application/json` [Error](#error) |

### `DELETE /api/v1/setup/restore/uploads/{id}`

Cancel a setup upload and delete what was received.

A check in progress is stopped and the file deleted. The setup token goes in the X-Setup-Token header.

- Operation ID: `cancelSetupRestoreUpload`
- Authentication: None

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `X-Setup-Token` | header | yes | string | The one-time setup token from the server log. |
| `id` | path | yes | string | Id of an open upload. |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Cancelled. | none |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 404 | No upload with this id is open (code not_found). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done), or a part is still being received (code upload_busy); try again in a moment. | `application/json` [Error](#error) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The server is busy (code busy) or a backup is being restored (code restoring). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/setup/restore/uploads/{id}/complete`

Check a fully received setup upload and tell what restoring it would do.

Works as POST /api/v1/admin/backup-uploads/{id}/complete: the check runs in the background and GET /api/v1/setup/restore/uploads/{id} gives the outcome. A file that passes is added to the backup folder as kind uploaded, and the outcome carries the preview of the restore in `preview`. Use the upload id to restore it. The setup token goes in the body or in the X-Setup-Token header; with the header the body may be empty.

- Operation ID: `completeSetupRestoreUpload`
- Authentication: None

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `X-Setup-Token` | header | no | string | The one-time setup token, when the body does not carry it. |
| `id` | path | yes | string | Id of an open upload. |

Request body (optional):

- `application/json`: [SetupTokenBody](#setuptokenbody)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The check has ended; `state` is ready or refused. | `application/json` [UploadStatus](#uploadstatus) |
| 202 | The file is being checked. | `application/json` [UploadStatus](#uploadstatus) |
| 400 | Malformed body (code invalid_request). | `application/json` [Error](#error) |
| 403 | Wrong setup token (code invalid_setup_token). | `application/json` [Error](#error) |
| 404 | No upload with this id is open or was checked in the last day (code not_found). | `application/json` [Error](#error) |
| 409 | Setup is complete (code setup_done), not all of the file was received (code upload_incomplete; `received` gives how much), or a part is still being received (code upload_busy). | `application/json` [UploadError](#uploaderror) |
| 429 | Too many wrong setup tokens from this address (code too_many_attempts). Retry-After gives seconds. | `application/json` [Error](#error) |
| 503 | The backup folder cannot be used (code folder_unavailable), the server is busy (code busy), shutting down (code unavailable) or restoring a backup (code restoring). | `application/json` [Error](#error) |

### `GET /api/v1/updates`

Whether a newer version of Scanopsis exists (admin only).

The server asks the GitHub API once a day, a minute after it starts, for the release branches of siyamsarker/scanopsis, while the setting updates.check_enabled is on. This endpoint reports the result of the last check; it sends no request itself. A development build never reports an update as available.

- Operation ID: `getUpdates`
- Authentication: Session, admin

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | What the last check found. | `application/json` [UpdateStatus](#updatestatus) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/users`

List users (admin only), ordered by id.

- Operation ID: `listUsers`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `after` | query | no | integer (int64, minimum 0, default 0) | Return users with an id greater than this value. |
| `limit` | query | no | integer (minimum 1, maximum 200, default 50) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | One page of users. | `application/json` [UserPage](#userpage) |
| 400 | Invalid parameter. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/users`

Add a person (admin only).

A local account gets a temporary password, which is in this response only: it is not stored, logged or audited, and the response is not cached. The person must change it, and set up two-factor authentication, at the first sign-in. The username follows the rules of the setup page (1 to 200 bytes, no control characters) and must not be taken by another local account (letter case counts, as at sign-in). A GitLab user is added by GitLab username, for the GitLab URL saved in the settings, and waits (pending) until the first sign-in: the first GitLab user of that GitLab instance to sign in with that username, in any letter case, is tied to the account for good and gets the role chosen here. GitLab provides the name and e-mail address. A GitLab user of the same instance with that username, waiting or signed in, in any letter case, is refused. Every new account is a viewer unless role says otherwise. Recorded in the audit log as user.created.

- Operation ID: `createUser`
- Authentication: Session, admin

Request body (required):

- `application/json`: [UserCreate](#usercreate)

Responses:

| Status | Description | Body |
|---|---|---|
| 201 | Added. temporary_password is set for a local account and null for a GitLab user. | `application/json` [UserWithPassword](#userwithpassword) |
| 400 | Invalid request body, username, name or e-mail address, or a name or e-mail address for a GitLab user (code invalid_request). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 409 | The username is taken (code username_taken), or a GitLab user was to be added while no GitLab URL is saved (code gitlab_not_configured). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `PATCH /api/v1/users/{id}`

Change a user's role, name or e-mail address, or disable or enable the user (admin only).

Disabling refuses every sign-in of the user (local and GitLab) and ends all of the user's sessions; enabling restores access. The name and e-mail address can be changed for local accounts only; GitLab provides those of a GitLab user. Recorded in the audit log as user.role_changed, user.disabled, user.enabled or user.updated. The changes of one request are saved together or not at all. Administrators cannot disable their own account, and the last enabled administrator can be neither disabled nor demoted. A GitLab user who has not signed in yet is not counted as an administrator who can sign in, and changing one is never refused.

- Operation ID: `updateUser`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Request body (required):

- `application/json`: [UserUpdate](#userupdate)

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Updated user. | `application/json` [User](#user) |
| 400 | Invalid request body, name or e-mail address (code invalid_request), or a name or e-mail address for a GitLab user (code gitlab_account). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No such user. | `application/json` [Error](#error) |
| 409 | The change would leave no enabled administrator (code last_admin), or none who can sign in with a sign-in method that is on (code no_admin_can_sign_in), or disables the caller's own account (code own_account). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `DELETE /api/v1/users/{id}`

Delete a user (admin only).

Removes the user with their sessions and recovery codes. Audit events keep the name they were recorded with. Recorded as user.deleted. A GitLab user who signs in again afterwards comes back as a new viewer while GitLab sign-up is on; disable the user instead to keep them out. Administrators cannot delete their own account or the last enabled administrator.

- Operation ID: `deleteUser`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Deleted. | none |
| 400 | Invalid id. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No such user. | `application/json` [Error](#error) |
| 409 | The user is the last enabled administrator (code last_admin), or the last one who can sign in with a sign-in method that is on (code no_admin_can_sign_in), or the caller (code own_account). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `DELETE /api/v1/users/{id}/mfa`

Reset a user's two-factor authentication (admin only).

Removes the TOTP secret and recovery codes and signs the user out everywhere; the user enrols again at the next sign-in.

- Operation ID: `resetUserMFA`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 204 | Reset. | none |
| 400 | Invalid id. | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No such user. | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `POST /api/v1/users/{id}/password`

Give a local account a new temporary password (admin only).

The temporary password is in this response only, as when the account is created. The account is signed out everywhere and must change the password at the next sign-in; its two-factor setup stays. Not for your own account (another administrator, or the reset-password command on the server, resets it) or a GitLab user. Recorded in the audit log as user.password_reset.

- Operation ID: `resetUserPassword`
- Authentication: Session, admin

Parameters:

| Name | In | Required | Type | Description |
|---|---|---|---|---|
| `id` | path | yes | integer (int64) |  |

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The new temporary password. | `application/json` [UserWithPassword](#userwithpassword) |
| 400 | Invalid id (code invalid_request), or a GitLab user (code gitlab_account). | `application/json` [Error](#error) |
| 401 | No valid session. | `application/json` [Error](#error) |
| 403 | The signed-in user lacks the required role. | `application/json` [Error](#error) |
| 404 | No such user. | `application/json` [Error](#error) |
| 409 | Your own account (code own_account). | `application/json` [Error](#error) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /api/v1/version`

- Operation ID: `getVersion`
- Authentication: None

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | Build information. | `application/json` [Version](#version) |
| 503 | The server is serving as many requests as it can and none became free within a few seconds (code busy). Nothing was done; retry after the number of seconds in Retry-After. | `application/json` [Error](#error) |

### `GET /healthz`

The health check. Checks that the server answers and that the database can be reached.

The database is checked over a connection of its own, so the check answers while requests wait for the pool; a result is reused for up to a second. The Docker health check of the image calls it. It replaces /readyz, which answers 404 since version 0.6.0.

- Operation ID: `healthz`
- Authentication: None

Responses:

| Status | Description | Body |
|---|---|---|
| 200 | The server and the database work. | `application/json` [Health](#health) |
| 503 | A part fails; the body names it, never the error. | `application/json` [Health](#health) |

### `GET /readyz`

Removed. Use /healthz.

The separate readiness check was replaced by /healthz in version 0.6.0. It answers 404 so that a monitor that still calls it reports a failure instead of reaching the web interface.

- Operation ID: `readyz`
- Authentication: None

Responses:

| Status | Description | Body |
|---|---|---|
| 404 | Always (code not_found), with a message that names /healthz. | `application/json` [Error](#error) |

## Schemas

### AuditEvent

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `action` | string | yes |  |
| `actor` | string | yes |  |
| `at` | string (date-time) | yes |  |
| `detail` | object | yes | Event details as recorded; never contains secrets. |
| `id` | integer (int64) | yes |  |

### AuditPage

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [AuditEvent](#auditevent) | yes |  |
| `next_before` | integer or null (int64) | yes |  |

### AuthMethods

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `gitlab` | boolean | yes |  |
| `local` | boolean | yes |  |

### BackupCheck

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `state` | string | yes | The backup is being checked; ask again. |

### BackupInfo

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `app_version` | string | yes | Version of Scanopsis that made the backup. |
| `created_at` | string (date-time) | yes | When the data was backed up. |
| `created_by` | string | yes | Who started the backup: an account (source:username), scheduler or setup. |
| `key_matches` | boolean | yes | The backup was made with the secret key this server runs with. Only such a backup can be restored. |
| `kind` | [BackupKind](#backupkind) | yes |  |
| `name` | string | yes |  |
| `newer_version` | boolean | yes | True when a newer version of Scanopsis made the backup (a newer file format or database schema): it cannot be restored by this version. A newer file format is also not readable. |
| `note` | string (maxLength 200) | yes | Why the backup was made, in plain text; empty when it has no note. |
| `original_name` | string | yes | The file name an uploaded backup had; empty for other kinds. |
| `problem` | string | no | Why the file cannot be used, when a check of the whole file found it damaged, for example "The file is damaged: the file ends too early." Absent when no problem is known. Backups that appear in the folder without being made or uploaded here are checked in the background, one at a time, after the other checks. |
| `readable` | boolean | yes | False when the manifest cannot be read, or a check of the whole file found it damaged (see problem): the backup can be downloaded and deleted but not restored. Without a manifest, only name, kind, size and created_at are known. |
| `schema` | integer (int64) | yes | Database schema version of the backup. |
| `size` | integer (int64) | yes | Bytes. |
| `uploaded_at` | string or null (date-time) | yes | When an uploaded backup arrived. |

### BackupKind

Type: string (one of `manual`, `scheduled`, `uploaded`, `before-restore`)

### BackupList

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `backups` | array of [BackupInfo](#backupinfo) | yes | Newest first. |
| `disk` | object | yes |  |
| `folder` | object | yes |  |
| `job` | [JobStatus](#jobstatus) | yes |  |
| `schedule` | [ScheduleStatus](#schedulestatus) | yes |  |
| `uploads` | array of [OpenUpload](#openupload) | yes | The open uploads of the admin panel, the oldest first. Cancel one with DELETE /api/v1/admin/backup-uploads/{id}. |

Properties of `disk`:

| Property | Type | Required | Description |
|---|---|---|---|
| `free_bytes` | integer (int64) | yes | Free space in the backup folder. |
| `used_bytes` | integer (int64) | yes | Total size of the backups. |

Properties of `folder`:

| Property | Type | Required | Description |
|---|---|---|---|
| `error` | string | no | Why the folder cannot be used and how to fix it. |
| `ok` | boolean | yes |  |
| `path` | string | yes |  |

### Error

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `error` | object | yes |  |

Properties of `error`:

| Property | Type | Required | Description |
|---|---|---|---|
| `code` | string | yes | Stable machine-readable code. |
| `message` | string | yes | Human-readable explanation and next step. |

### Health

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `database` | string (one of `ok`, `unreachable`) | yes |  |
| `server` | string (one of `ok`) | yes |  |
| `status` | string (one of `ok`, `fail`) | yes |  |

### IngestResult

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `counts` | [SeverityCounts](#severitycounts) | yes |  |
| `fixable` | integer | yes |  |
| `replaced` | boolean | yes | An earlier upload for the same job, artifact and kind was replaced. |
| `scan_id` | integer (int64) | yes |  |
| `secrets` | integer | yes |  |
| `service_created` | boolean | yes |  |
| `service_id` | integer (int64) | yes |  |
| `sonar_key_ignored` | string or null (one of `sonar_key_pending`, `key_linked_to_other_service`, `service_has_other_key`, ``) | yes | Why the sonar_key of the upload was not set on the service by this upload: sonar_key_pending (no SonarQube analysis of the key that names this GitLab project arrived in the last 7 days; the declaration is kept and the key is set when one arrives), key_linked_to_other_service (another service, maybe an archived one, has the key) or service_has_other_key (the service has a different key, which is kept). null when the key was set, was the service's key already, or sonar_key was not given. The scan is stored either way. |
| `suppressed` | integer | yes |  |

### JobProgress

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `bytes` | integer (int64) | yes | Table data copied so far. |
| `table` | string | yes | Table being copied. |
| `tables_done` | integer | yes |  |
| `tables_total` | integer | yes |  |

### JobStatus

The current or last backup or restore job. A finished job stays done or failed until the next one starts.

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `finished_at` | string or null (date-time) | yes |  |
| `kind` | [BackupKind](#backupkind) | no |  |
| `message` | string | no | What happens or went wrong, in a sentence. |
| `name` | string | no | For a backup, the new file once written; for a restore, the backup being restored. |
| `percent` | integer (minimum 0, maximum 100) | yes | How far the job has come, counted in bytes: for a backup, the table data written against an estimate from the size of each table; for a restore, one scale for the whole job that only moves forward: the file read by the check (0 to 10%), the backup of the current data when it is taken (10 to 40%), and the file read by the load (the rest). 100 only once the job is done. |
| `progress` | [JobProgress](#jobprogress) | yes |  |
| `started_at` | string or null (date-time) | yes |  |
| `state` | string (one of `idle`, `backing_up`, `restoring`, `done`, `failed`) | yes |  |
| `type` | string (one of `backup`, `restore`) | no | Absent while idle. |

### LocalLoginRequest

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `password` | string (minLength 1, maxLength 1024) | yes |  |
| `username` | string (minLength 1, maxLength 200) | yes |  |

### MFACode

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `code` | string (maxLength 64) | yes | A 6-digit TOTP code or a recovery code (xxxxx-xxxxx-xxxxx-xxxxx; codes of the older form xxxxx-xxxxx are still accepted until used). Case, spaces and hyphens do not matter. |

### MFAEnrollment

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `otpauth_uri` | string | yes | otpauth://totp/... URI for a QR code. |
| `secret` | string | yes | Base32 secret for manual entry. |

### Me

Type: [User](#user) + object

| Property | Type | Required | Description |
|---|---|---|---|
| `created_at` | string (date-time) | yes |  |
| `disabled_at` | string or null (date-time) | yes | When an administrator disabled the user; null while the user may sign in. |
| `email` | string | yes |  |
| `id` | integer (int64) | yes |  |
| `last_login_at` | string or null (date-time) | yes |  |
| `mfa_enrolled` | boolean | yes | The user has a confirmed TOTP enrolment. |
| `mfa_verified` | boolean | yes | This session has passed the second factor. |
| `must_change_password` | boolean | yes |  |
| `name` | string | yes |  |
| `pending` | boolean | yes | A GitLab user an administrator added who has not signed in yet; the account is tied to the GitLab user at the first sign-in. |
| `role` | [Role](#role) | yes |  |
| `source` | string (one of `gitlab`, `local`) | yes |  |
| `username` | string | yes |  |

### OpenUpload

An upload of the admin panel that is open, for example one whose page was closed during the upload.

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `file_name` | string | yes |  |
| `id` | string | yes |  |
| `received` | integer (int64) | yes | Bytes stored so far. |
| `size` | integer (int64) | yes |  |
| `state` | string (one of `uploading`, `checking`) | yes | uploading while parts are sent, checking while the server checks the complete file. |
| `updated_at` | string (date-time) | yes | When the last part arrived, or the check started. |

### Overview

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `artifacts` | array of [ScanSummary](#scansummary) | yes | Latest scan per artifact key and kind for the ref: all tags of an image share one entry, its newest scan. |
| `by_class` | map of [SeverityCounts](#severitycounts) | yes | Counts per Trivy result class (os-pkgs, lang-pkgs). |
| `counts` | [SeverityCounts](#severitycounts) | yes |  |
| `data_at` | string or null (date-time) | yes | Scan time of the newest scan in this overview. |
| `fixable` | integer | yes |  |
| `fixed_since_previous` | integer | yes |  |
| `new_since_previous` | integer | yes |  |
| `ref` | string or null | yes | The ref shown. null when no ref was requested or chosen and the service has no scans yet. |
| `ref_source` | [RefSource](#refsource) | yes |  |
| `refs` | array of string | yes | Refs with scans, most recent first. |
| `secrets` | integer | yes |  |
| `service` | [Service](#service) | yes |  |
| `suppressed` | integer | yes |  |
| `top_packages` | array of [PackageImpact](#packageimpact) | yes | Packages whose upgrade clears the most risk points first; then the most findings it fixes, the most severe finding it fixes, the package name and the installed version, the order of the upgrade plan in the findings. Packages without a fix come last, the most risk, the most findings and the most severe first. |

### PackageImpact

One installed package and what upgrading it clears. Risk points weigh each finding critical 10, high 5, medium 3, low 1, unknown 5 (the OWASP Dependency-Track weights).

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `by_severity` | [SeverityCounts](#severitycounts) | yes | All the package's open findings per severity. |
| `findings` | integer | yes | All the package's open findings. |
| `fix_version` | string | yes | Highest fixed version among the findings; upgrading to it clears the fixable ones. Empty when none is fixable. |
| `fixable` | integer | yes | Findings that report a fixed version: those the upgrade to fix_version fixes. |
| `fixable_by_severity` | [SeverityCounts](#severitycounts) | yes | The fixable findings per severity, which the service page's Fix first shows for a package with a fix. |
| `installed_version` | string | yes |  |
| `pkg_name` | string | yes |  |
| `risk` | integer | yes | Risk points of all the findings. |
| `risk_cleared` | integer | yes | Risk points of the fixable findings, which the upgrade to fix_version clears. |

### PasswordChange

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `current_password` | string (minLength 1, maxLength 1024) | yes |  |
| `new_password` | string (minLength 12, maxLength 1024) | yes |  |

### Portfolio

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `generated_at` | string (date-time) | yes |  |
| `items` | array of [PortfolioItem](#portfolioitem) | yes |  |
| `totals` | object | yes |  |

Properties of `totals`:

| Property | Type | Required | Description |
|---|---|---|---|
| `failing_quality_gates` | integer | yes |  |
| `fixable` | integer | yes |  |
| `services` | integer | yes |  |
| `services_with_critical` | integer | yes |  |

### PortfolioHistory

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `days` | array of object | yes | The state of the listed services together at 7, 6, ... and 1 times 24 hours before generated_at, oldest first. |
| `generated_at` | string (date-time) | yes |  |
| `services` | array of object | yes | Every non-archived service with at least one scan on its dashboard ref, by id. |

### PortfolioItem

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `counts` | [SeverityCounts](#severitycounts) | yes |  |
| `coverage` | number or null | yes |  |
| `fixable` | integer | yes |  |
| `last_analysis_at` | string or null (date-time) | yes |  |
| `last_scan_at` | string or null (date-time) | yes |  |
| `maintainability_rating` | [Rating](#rating) | yes |  |
| `quality_gate_status` | string or null | yes |  |
| `ref` | string or null | yes | Ref the numbers come from: the dashboard branch when chosen, else the ref with the most recent scan. |
| `ref_source` | string (one of `default`, `latest`) | yes | default: the administrator's chosen dashboard branch; latest: the ref with the most recent scan. |
| `reliability_rating` | [Rating](#rating) | yes |  |
| `secrets` | integer | yes |  |
| `security_rating` | [Rating](#rating) | yes |  |
| `service` | [Service](#service) | yes |  |

### Rating

null when SonarQube did not report the metric.

Type: string or null (one of `A`, `B`, `C`, `D`, `E`, ``)

### RecoveryCodes

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `recovery_codes` | array of string | yes |  |

### RefSource

How the ref was chosen: requested (the ref parameter), default (the dashboard branch an administrator chose, even without scans yet) or latest (the ref with the most recent scan).

Type: string (one of `requested`, `default`, `latest`)

### RestorePreview

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `info` | [BackupInfo](#backupinfo) | yes |  |
| `key_matches` | boolean | yes | False when another secret key made the backup. |
| `oldest_scan_at` | string or null (date-time) | yes |  |
| `retention_days` | integer | yes | The retention period the restored installation will have. |
| `scans_removed_by_retention` | integer (int64) | yes | Scans of the backup that the next data clean-up deletes. |
| `schema_ok` | boolean | yes | False when a newer version of Scanopsis made the backup. |

### RestoreRequest

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `code` | string | yes | A current TOTP code of the administrator. Recovery codes are not accepted. |
| `confirm` | string | yes |  |
| `skip_safety_backup` | boolean (default false) | no | Do not back up the current data first. |

### RestoreStatus

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `finished_at` | string or null (date-time) | yes |  |
| `message` | string | yes | What happens, in a sentence; names no backup or account. |
| `percent` | integer (minimum 0, maximum 100) | yes | How far the restore has come, counted in bytes of the file read (see JobStatus). |
| `restart_required` | boolean | yes | True only when the restore replaced the data, or may have (PostgreSQL did not confirm the commit), and Scanopsis must restart to finish it (state failed). The message says which. The API stays in restore mode until the restart. |
| `state` | string (one of `idle`, `backing_up`, `restoring`, `done`, `failed`) | yes |  |

### Role

Type: string (one of `admin`, `viewer`)

### Scan

Type: [ScanSummary](#scansummary) + object

| Property | Type | Required | Description |
|---|---|---|---|
| `artifact_key` | string | yes | The artifact: the image name without its tag and digest, the scanned folder relative to the repository (. for the repository itself), or the artifact parameter of the upload. Scans with the same service, artifact key and kind are the same artifact. |
| `artifact_name` | string | yes | The name as the report gave it, with the tag of an image (web-frontend-stage:4). |
| `commit_sha` | string | yes |  |
| `commit_url` | string or null | yes |  |
| `counts` | [SeverityCounts](#severitycounts) | yes |  |
| `fixable` | integer | yes |  |
| `gitlab_job_id` | integer (int64) | yes |  |
| `gitlab_pipeline_id` | integer (int64) | yes |  |
| `gitlab_project_path` | string | yes |  |
| `id` | integer (int64) | yes |  |
| `job_url` | string or null | yes |  |
| `kind` | string (one of `image`, `secret-fs`) | yes |  |
| `pipeline_url` | string or null | yes | Link into GitLab; null when the GitLab URL is not configured. |
| `received_at` | string (date-time) | yes |  |
| `ref` | string | yes |  |
| `ref_protected` | boolean | yes |  |
| `scanned_at` | string (date-time) | yes |  |
| `secrets` | integer | yes |  |
| `service_id` | integer (int64) | yes |  |
| `suppressed` | integer | yes |  |
| `trivy_version` | string | yes |  |

### ScanDiff

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `base` | [ScanSummary](#scansummary) or null | yes | The scan compared with, as in previous_scan_id. |
| `fixed` | array of [Vulnerability](#vulnerability) | yes | At most 500 findings, the most severe first. |
| `fixed_counts` | [SeverityCounts](#severitycounts) | yes | Every fixed finding by its severity in the base scan, listed or not. |
| `fixed_total` | integer | yes | Number of fixed findings, including any not listed in fixed. |
| `new` | array of [Vulnerability](#vulnerability) | yes | At most 500 findings, the most severe first. |
| `new_counts` | [SeverityCounts](#severitycounts) | yes | Every new finding by severity, listed or not. |
| `new_total` | integer | yes | Number of new findings, including any not listed in new. |
| `previous_scan_id` | integer or null (int64) | yes | The scan compared with: the base asked for, else the previous scan of the same ref. null when there is none. |
| `scan_id` | integer (int64) | yes |  |
| `truncated` | boolean | yes | True when new, fixed or unchanged_items lists fewer findings than new_total, fixed_total or unchanged. |
| `unchanged` | integer | yes |  |
| `unchanged_counts` | [SeverityCounts](#severitycounts) | yes | Every unchanged finding by its severity in this scan. |
| `unchanged_items` | array of [Vulnerability](#vulnerability) | yes | At most 100 findings present in both scans, the most severe first, as reported in this scan. |

### ScanPage

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [ScanSummary](#scansummary) | yes |  |
| `next_before` | integer or null (int64) | yes |  |

### ScanSummary

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `artifact_key` | string | yes | The artifact: the image name without its tag and digest, the scanned folder relative to the repository (. for the repository itself), or the artifact parameter of the upload. Scans with the same service, artifact key and kind are the same artifact. |
| `artifact_name` | string | yes | The name as the report gave it, with the tag of an image (web-frontend-stage:4). |
| `commit_sha` | string | yes |  |
| `counts` | [SeverityCounts](#severitycounts) | yes |  |
| `fixable` | integer | yes |  |
| `gitlab_job_id` | integer (int64) | yes |  |
| `gitlab_pipeline_id` | integer (int64) | yes |  |
| `id` | integer (int64) | yes |  |
| `kind` | string (one of `image`, `secret-fs`) | yes |  |
| `received_at` | string (date-time) | yes |  |
| `ref` | string | yes |  |
| `ref_protected` | boolean | yes |  |
| `scanned_at` | string (date-time) | yes |  |
| `secrets` | integer | yes |  |
| `service_id` | integer (int64) | yes |  |
| `suppressed` | integer | yes |  |
| `trivy_version` | string | yes |  |

### ScheduleStatus

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `dismissed` | boolean | yes | An administrator dismissed the failure of the last scheduled backup; the next scheduled run sets it back to false. |
| `enabled` | boolean | yes | The backup schedule is on now. |
| `error` | string | yes | Why the last scheduled backup failed; empty after a success. |
| `last_run_at` | string or null (date-time) | yes | When the last scheduled backup ran; null before the first. |
| `ok` | boolean | yes |  |

### SecretFinding

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `artifact_key` | string | yes | The artifact of the scan (see ScanSummary): . for the repository itself. |
| `artifact_name` | string | yes | The scanned folder as reported. |
| `category` | string | yes |  |
| `end_line` | integer | yes |  |
| `id` | integer (int64) | yes |  |
| `rule_id` | string | yes |  |
| `scan_id` | integer (int64) | yes |  |
| `severity` | [Severity](#severity) | yes |  |
| `start_line` | integer | yes |  |
| `suppressed` | boolean | yes |  |
| `target` | string | yes |  |
| `title` | string | yes |  |

### SecretFindingList

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [SecretFinding](#secretfinding) | yes |  |

### Service

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `archived` | boolean | yes |  |
| `created_at` | string (date-time) | yes |  |
| `created_via` | string (one of `ingest`, `manual`) | yes |  |
| `default_ref` | string or null | yes | The branch (ref) an administrator chose for the dashboards of this service. null when none was chosen; the dashboards then show the ref with the most recent scan. The ref need not have scans yet. |
| `gitlab_project_id` | integer or null (int64) | yes |  |
| `gitlab_project_path` | string | yes |  |
| `id` | integer (int64) | yes |  |
| `name` | string | yes |  |
| `sonar_key_declared` | string or null | no | The SonarQube key the service's pipeline declared in an upload (sonar_key) that waits for a SonarQube analysis of the key naming the service's GitLab project; until then no analysis of another key is linked to the service by the scanner properties. null when none waits. Setting or clearing sonar_project_key clears it, and so does an update with sonar_key_declared null while the service has no key. Given by the service endpoints (list, get, create, update) only. |
| `sonar_key_declared_at` | string or null (date-time) | no | When the waiting sonar_key_declared was declared; null when none waits. Given by the service endpoints only. |
| `sonar_project_key` | string or null | yes |  |

### ServiceCreate

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `gitlab_project_path` | string (minLength 1, maxLength 500) | yes |  |
| `name` | string (maxLength 200) | no | Defaults to the last path segment. |
| `sonar_project_key` | string (maxLength 400) | no |  |

### ServicePage

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [Service](#service) | yes |  |
| `next_after` | integer or null (int64) | yes |  |

### ServiceSonar

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `history` | array of [SonarAnalysis](#sonaranalysis) | yes | Newest first, including latest. |
| `latest` | [SonarAnalysis](#sonaranalysis) or null | yes |  |
| `sonar_project_key` | string or null | yes |  |

### ServiceUpdate

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `archived` | boolean | no |  |
| `default_ref` | string or null (minLength 1, maxLength 255) | no | Chooses the dashboard branch; null clears the choice. Trimmed; no control characters. It need not have scans yet. |
| `name` | string (minLength 1, maxLength 200) | no |  |
| `sonar_key_declared` | null | no | Only null, which cancels the key the service's pipeline declared that waits for confirmation (Cancel waiting key). It never unlinks: it clears the declaration only while the service has no SonarQube key. When SonarQube confirmed the key and it was linked in the meantime, nothing changes and the answer shows the linked key. Recorded only when a waiting key was cleared. |
| `sonar_project_key` | string or null (maxLength 400) | no | null unlinks. Setting or clearing the key also clears a key the service's pipeline declared that waits for confirmation (sonar_key_declared). |

### Session

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `client_ip` | string | yes | Client address when the session started; empty if not recorded. |
| `created_at` | string (date-time) | yes |  |
| `current` | boolean | yes | This is the session making the request. |
| `expires_at` | string (date-time) | yes | Absolute expiry; the session ends earlier after the idle timeout. |
| `id` | integer (int64) | yes | Stable number of the session. |
| `last_seen_at` | string (date-time) | yes | Last request, to the minute. |
| `mfa_verified` | boolean | yes | The session has passed the second factor. |
| `user_agent` | string | yes | First 200 bytes of the User-Agent header when the session started; empty if not recorded. |

### SessionList

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [Session](#session) | yes |  |

### SessionsEnded

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `ended` | integer (int64) | yes | Number of sessions that ended. |

### Setting

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `description` | string | yes |  |
| `env_var` | string | yes | Environment variable that seeds this setting. |
| `is_set` | boolean | yes | For secrets, whether a value exists. |
| `key` | string | yes |  |
| `locked` | boolean | yes | The environment turns the setting off whatever is saved (SCANOPSIS_UPDATE_CHECK_ENABLED=false); it cannot be turned on. False for every other setting. |
| `secret` | boolean | yes |  |
| `source` | string (one of `default`, `env`, `ui`) | yes |  |
| `type` | string (one of `string`, `url`, `boolean`, `duration`, `string_list`, `integer`) | yes |  |
| `updated_at` | string or null (date-time) | no |  |
| `updated_by` | string or null | no |  |
| `value` | null or string or boolean or integer or array of string | yes | Current value; always null for secrets. |

### SettingList

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [Setting](#setting) | yes |  |

### SettingUpdate

Type: map of null or string or boolean or integer or array of string

### SettingsError

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `error` | object | yes |  |

Properties of `error`:

| Property | Type | Required | Description |
|---|---|---|---|
| `code` | string | yes |  |
| `fields` | map of string | yes | Problem per setting key. |
| `message` | string | yes |  |

### SetupRequest

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `password` | string (minLength 12, maxLength 1024) | yes |  |
| `token` | string (maxLength 200) | yes |  |
| `username` | string (minLength 1, maxLength 200) | yes |  |

### SetupRestoreRequest

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `confirm` | string | yes |  |
| `token` | string | yes | The one-time setup token from the server log. |
| `upload_id` | string | yes | Id of a completed setup upload. |

### SetupStatus

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `required` | boolean | yes |  |

### SetupTokenBody

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `token` | string | yes | The one-time setup token from the server log. |

### SetupTokenCheck

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `token` | string | yes | The one-time setup token from the server log. |

### SetupUploadStart

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `file_name` | string (minLength 1, maxLength 255) | yes |  |
| `size` | integer (int64, minimum 1) | yes |  |
| `token` | string | yes | The one-time setup token from the server log. |

### Severity

Type: string (one of `CRITICAL`, `HIGH`, `MEDIUM`, `LOW`, `UNKNOWN`)

### SeverityCounts

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `critical` | integer | yes |  |
| `high` | integer | yes |  |
| `low` | integer | yes |  |
| `medium` | integer | yes |  |
| `unknown` | integer | yes |  |

### SonarAnalysis

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `analysed_at` | string (date-time) | yes |  |
| `conditions` | array of object | yes |  |
| `coverage` | number or null | yes |  |
| `duplicated_lines_density` | number or null | yes |  |
| `gitlab_pipeline_id` | integer or null (int64) | yes |  |
| `id` | integer (int64) | yes |  |
| `maintainability_rating` | [Rating](#rating) | yes |  |
| `measures` | map of string | yes | Every measure as reported by SonarQube, by metric key. |
| `mode` | string (one of `mqr`, `standard`, ``) | yes |  |
| `project_url` | string or null | yes | Link to the project in SonarQube. |
| `quality_gate_status` | string (one of `OK`, `WARN`, `ERROR`, `NONE`, ``) | yes |  |
| `reliability_rating` | [Rating](#rating) | yes |  |
| `revision` | string | yes |  |
| `security_rating` | [Rating](#rating) | yes |  |
| `security_review_rating` | [Rating](#rating) | yes |  |

### SonarIntegration

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `configured` | boolean | yes |  |
| `last_sync_at` | string or null (date-time) | yes |  |
| `last_sync_error` | string or null | yes |  |
| `last_webhook_at` | string or null (date-time) | yes |  |
| `recent_deliveries` | array of object | yes |  |
| `server_version` | string or null | yes |  |

### TrendPoint

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `artifact_key` | string | yes | The artifact of the scan (see ScanSummary). |
| `artifact_name` | string | yes | The name as reported, with the tag of an image. |
| `commit_sha` | string | yes |  |
| `counts` | [SeverityCounts](#severitycounts) | yes |  |
| `fixable` | integer | yes |  |
| `fixed` | integer | yes | Findings of the previous scan that this scan no longer has, as fixed_total of the scan diff counts them. |
| `gitlab_pipeline_id` | integer (int64) | yes |  |
| `kind` | string (one of `image`, `secret-fs`) | yes |  |
| `new` | [SeverityCounts](#severitycounts) | yes | Findings of this scan that the previous scan did not have, by severity, as new_total of the scan diff counts them. A first scan has every finding new; a secret scan has none. |
| `previous_scan_id` | integer or null (int64) | yes | The previous scan of the same ref, artifact key and kind, which may be older than the window. null for a first scan. |
| `ref` | string | yes |  |
| `scan_id` | integer (int64) | yes |  |
| `scanned_at` | string (date-time) | yes |  |

### Trends

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `points` | array of [TrendPoint](#trendpoint) | yes | The newest 300 scans of the window at most, by scan time over every ref listed, oldest first. |
| `ref` | string or null | yes |  |
| `ref_source` | [RefSource](#refsource) | yes |  |
| `total` | integer | yes | Number of scans in the window, including any left out of points. |
| `truncated` | boolean | yes | True when the oldest scans of the window were left out because more than 300 fall in it. |

### TrivyIntegration

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `configured` | boolean | yes | The GitLab URL is set, so ID tokens can be verified. |
| `daily` | array of object | yes | Uploads and recorded rejections per UTC day over the last 30 days, oldest first, today last; days without either have zeros. |
| `last_upload_at` | string or null (date-time) | yes |  |
| `recent_rejections` | array of object | yes |  |
| `rejections_24h` | integer | yes | Recorded rejections in the last 24 hours. Rate-limited requests are not recorded and the number of recorded rejections per client address is bounded for rejections before the namespace and protected-ref checks. |
| `uploads_24h` | integer | yes |  |

### UpdateStatus

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `available` | boolean | yes | Whether latest is newer than current. Never true for a development build. |
| `checked_at` | string or null (date-time) | yes | When the last check that succeeded ran. |
| `command` | string | yes | The command that upgrades to latest; empty unless available. |
| `current` | string | yes | The running version without the leading v. |
| `enabled` | boolean | yes | Whether the daily check is on. While it is off, only current is set. |
| `error` | string | yes | Set while the last check failed: Could not check for new versions. |
| `latest` | string | yes | The newest release; empty before a check succeeded. |
| `notes_url` | string | yes | The upgrade notes from current to latest; empty unless available. |

### UploadError

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `error` | object | yes |  |

Properties of `error`:

| Property | Type | Required | Description |
|---|---|---|---|
| `code` | string | yes |  |
| `message` | string | yes |  |
| `received` | integer (int64) | no | For offset_mismatch and upload_incomplete, the bytes the server has. |

### UploadStart

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `file_name` | string (minLength 1, maxLength 255) | yes | The name of the file being uploaded; kept as original_name. |
| `size` | integer (int64, minimum 1) | yes | Size of the whole file in bytes. |

### UploadStatus

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `backup` | [BackupInfo](#backupinfo) | no | The backup a ready upload became. |
| `chunk_size` | integer | yes | The largest part the server takes (8 MiB). |
| `file_name` | string | yes |  |
| `id` | string | yes | 128-bit random id in hex. |
| `preview` | [RestorePreview](#restorepreview) | no | On the setup screen, the preview of restoring a ready upload. |
| `reason` | object | no | Why a refused upload failed, with the code and message an error answer would carry (for example invalid_backup, key_mismatch, newer_schema, no_space, or already_listed for a copy of a backup the list holds already, on the admin panel). |
| `received` | integer (int64) | yes | Bytes stored so far; the next part starts here. |
| `size` | integer (int64) | yes |  |
| `state` | string (one of `uploading`, `checking`, `ready`, `refused`, `cancelled`) | yes | uploading while parts are sent; checking once the upload was completed, while the server checks the file; ready when it passed and was added to the backups; refused when it failed and was deleted; cancelled when someone cancelled it (from any page), so a page that still follows it can tell it apart from an upload the server no longer knows, as after a restart (404). |

Properties of `reason`:

| Property | Type | Required | Description |
|---|---|---|---|
| `code` | string | yes |  |
| `message` | string | yes |  |

### User

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `created_at` | string (date-time) | yes |  |
| `disabled_at` | string or null (date-time) | yes | When an administrator disabled the user; null while the user may sign in. |
| `email` | string | yes |  |
| `id` | integer (int64) | yes |  |
| `last_login_at` | string or null (date-time) | yes |  |
| `mfa_enrolled` | boolean | yes | The user has a confirmed TOTP enrolment. |
| `name` | string | yes |  |
| `pending` | boolean | yes | A GitLab user an administrator added who has not signed in yet; the account is tied to the GitLab user at the first sign-in. |
| `role` | [Role](#role) | yes |  |
| `source` | string (one of `gitlab`, `local`) | yes |  |
| `username` | string | yes |  |

### UserCreate

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `email` | string (maxLength 254) | no | Local accounts only: empty, or one @ with text on both sides and no spaces. Spaces around it are removed. |
| `name` | string (maxLength 200) | no | Local accounts only. Spaces around it are removed. |
| `role` | [Role](#role) | no |  |
| `source` | string (one of `local`, `gitlab`) | yes |  |
| `username` | string (minLength 1, maxLength 255) | yes | The local username (1 to 200 bytes, no control characters), or the GitLab username, as GitLab allows it: ASCII letters, digits, '_', '-' and '.', not starting with '-', not ending in '.', '.git' or '.atom', at most 255 characters. A GitLab username matches in any letter case. |

### UserPage

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [User](#user) | yes |  |
| `next_after` | integer or null (int64) | yes | Pass as `after` to get the next page; null on the last page. |

### UserUpdate

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `disabled` | boolean | no | true disables the user and ends their sessions; false enables the user. |
| `email` | string (maxLength 254) | no | Local accounts only: empty, or one @ with text on both sides and no spaces. |
| `name` | string (maxLength 200) | no | Local accounts only. Spaces around it are removed. |
| `role` | [Role](#role) | no |  |

### UserWithPassword

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `temporary_password` | string or null | yes | The temporary password of a local account, shown only in this response; null for a GitLab user. |
| `user` | [User](#user) | yes |  |

### Version

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `commit` | string | yes |  |
| `go` | string | yes |  |
| `version` | string | yes |  |

### Vulnerability

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `artifact_key` | string | yes | The artifact of the scan (see ScanSummary). |
| `artifact_name` | string | yes | The name of the scanned artifact as reported, with the tag of an image. |
| `class` | string | yes |  |
| `first_seen_at` | string (date-time) | yes | Scan time of the earliest scan of the same ref and artifact that contains this finding (vuln_id, pkg_name, target). |
| `fixed_version` | string | yes | Empty when no fix is available. |
| `id` | integer (int64) | yes |  |
| `installed_version` | string | yes |  |
| `pkg_name` | string | yes |  |
| `pkg_path` | string | yes |  |
| `pkg_type` | string | yes |  |
| `primary_url` | string | yes |  |
| `scan_id` | integer (int64) | yes |  |
| `severity` | [Severity](#severity) | yes |  |
| `status` | string | yes |  |
| `suppressed` | boolean | yes |  |
| `suppression` | string | yes | Reason recorded by Trivy for a suppressed finding. |
| `target` | string | yes | The Trivy target. The OS packages of an image, which Trivy names after the scanned image and tag, are named after the artifact instead (web-frontend-stage (alpine 3.20.3)), so the same finding has the same target in every tag. |
| `title` | string | yes |  |
| `vuln_id` | string | yes |  |

### VulnerabilityPage

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `items` | array of [Vulnerability](#vulnerability) | yes |  |
| `next_after` | integer or null (int64) | yes |  |

### VulnerabilitySearch

Type: object

| Property | Type | Required | Description |
|---|---|---|---|
| `counts` | [SeverityCounts](#severitycounts) | yes | Every matching finding by the severity reported for it, listed or not. |
| `fixed_versions` | array of string | yes | Distinct fixed versions reported over every match, at most 20. |
| `items` | array of object | yes |  |
| `primary_url` | string | yes | An advisory URL reported for the vulnerability, empty when none was. |
| `scope` | string (one of `dashboard`, `all`) | yes | The scope that was searched, as asked for. The totals below count within it. |
| `title` | string | yes | A title reported for the vulnerability, empty when none was. Over every match. |
| `total_artifacts` | integer (int64) | yes | Number of artifacts (per service and artifact key) with at least one such finding in the scope. |
| `total_findings` | integer (int64) | yes | Number of unsuppressed findings of this ID in the current scans of the scope, including any not listed in items. |
| `total_services` | integer (int64) | yes | Number of non-archived services with at least one such finding in the scope. |
| `truncated` | boolean | yes | True when total_findings exceeds the 1000 findings listed. The listed ones are the most severe, then by service name. |
| `vuln_id` | string | yes |  |

---

[Back to the README](../README.md) · [All guides](../README.md#documentation) · Found a mistake? [Open an issue](https://github.com/siyamsarker/scanopsis/issues)
