# Shield - Cold Recovery Share Storage Service

<div align="center">
  <h4>
    <a href="https://www.opensigner.dev">
      OpenSigner Documentation
    </a>
  </h4>
</div>


## Overview
Shield by Openfort is a secure service dedicated to the protection of sensitive data. It ensures the confidentiality and security of data management by offering a robust framework for storing secrets and encryption parameters.

---
## **Understanding Shares, Projects, and Encryption**
#### **1. Shares**

A **share** is a crucial part of a user's private key. Shares can be stored in different ways based on their entropy:

- **Plain (Entropy: None):** The share is stored directly without encryption.
- **Encrypted by User (Entropy: User):** The share is externaly encrypted and its parameters can be stored:
  - **Salt:** A string used to introduce randomness into the encryption process.
  - **Iterations:** The number of iterations used in the encryption algorithm.
  - **Length:** The length of the resulting encrypted data.
  - **Digest:** The hashing algorithm used (e.g., SHA-256).
- **Encrypted by Project (Entropy: Project):** The share is encrypted using a project-wide encryption key. This key is split into two parts:
  - **Part 1:** Stored securely in the database.
  - **Part 2 (Encryption Part):** Provided to the client via the API when a project is created or when the endpoint to generate it is called.

#### **2. Projects**

A **project** serves as a container for a group of users and its shares and authentication methods. Projects are identified by an `API Key` and secured by an `API Secret`. The project handles encryption in a consistent manner for all its shares:

- **Project Encryption Key:** Projects can generate an encryption key in two ways:
  - **During Creation:** Using the `GenerateEncryptionKey` field in the `CreateProject` request.
  - **After Creation:** By calling the `/project/encryption-key` endpoint. This endpoint not only generates an encryption key but also encrypts all stored shares with "None" entropy.

#### **3. Handling Encryption with Shares**

**Project Entropy:** When a project encrypts shares, the following happens:

- A random encryption key is generated and split into two parts:
  - **Part 1:** Stored in the database.
  - **Part 2 (Encryption Part):** Provided through the API and required for any operation involving the share (except deletion).

**Providing the Encryption Part:** There are two ways to provide this encryption part when interacting with shares:

1. **Direct Provision:**
  - **Register/Update Share:** Include the `encryption_part` field in the request body.
  - **Get Share:** Use the `X-Encryption-Part` header.

2. **Using an Encryption Session:**
  - **Session Creation:** Call the `/project/encryption-session` endpoint with the `encryption_part` to create a session. This session is one-time use and returns a `session_id`.
  - **Register/Update Share:** Use the `encryption_session` field in the request body.
  - **Get Share:** Use the `X-Encryption-Session` header.

**Projects with 2FA enabled:** reading or updating a project-encrypted share requires an encryption session created with the user's OTP code. Registering a project-encrypted share also accepts a one-time signup session for the authenticated user. Request it with `dangerously_skip_verification: true` and no contact details at `POST /project/otp`, then create the session without an OTP code. A raw encryption part on these user routes returns `428 Precondition Required` with code `OTP_MISSING`. Registration with the project API secret is available at `POST /admin/preregister`.

When more than one authentication provider is configured, send `auth_provider` with the same value (`custom` or `openfort`) to both `POST /project/otp` and `POST /project/encryption-session`.

To switch a project-encrypted share to password or passkey recovery on a 2FA project, first read that share with a verified session. Send the same session ID in `X-Encryption-Session` when updating. The read authorizes one update of that share version within one minute.


#### **4. User Authentication and Providers**

Users are automatically associated with a project based on the provided API key. To authenticate users (using access tokens), the project must register a provider. There are two types of providers:

1. **Openfort Provider:**
  - The project integrates with Openfort to validate user credentials.
  - When using this provider:
    - Specify `X-Auth-Provider: openfort` in the request.
    - If Openfort authentication is using Third Party provide `X-Openfort-Provider` and `X-Openfort-Token-Type` headers for user authentication details.

2. **Custom Provider:**
  - The project provides OIDC-compatible information, such as a JWK URL or a PEM certificate and key type.
  - When using this provider:
    - Specify `X-Auth-Provider: custom` in the request.
  - A JWK URL must be `https` on a public host. Shield resolves the host itself
    and refuses loopback, private, link-local (including cloud metadata),
    CGNAT and other non-public addresses, re-checks every redirect (at most 3),
    and caps the response at 1 MiB. A URL that breaks these rules is rejected
    with `400 PV_CFG_INVALID` when the provider is added or updated.
  - To let tenants use an internal or plain-HTTP JWK host (for example an auth
    service on the same private network), the operator lists it in
    `JWK_ALLOWED_HOSTS` as comma-separated `host` or `host:port` entries.
  - Optional `audience` and `issuer` (at most 255 characters each): when set,
    tokens must carry a matching `aud` and an equal `iss`, or they are rejected
    with `401`. Set them whenever the JWK set signs tokens for other
    applications too, as shared identity providers do. Send an empty string on
    update to remove a check.

**Important Notes:**
- The `X-Auth-Provider` header is mandatory for the Shares API to specify which authentication method is being used.
- For Openfort, `X-Openfort-Provider` and `X-Openfort-Token-Type` are required headers to detail the specific authentication context.

## Endpoints
### **1. Share API Endpoints**

#### **1.1 Register Share**

- **Endpoint:** `POST /shares`
- **Request:**
  - **Type:** `RegisterShareRequest`
    - Mandatory header `Authorization` with access token and `X-API-Key` with project's api key
    - Mandatory header `X-Auth-Provider` and optional `X-Openfort-Provider` and `X-Openfort-Token-Type` for user authentication
    - Project encryption details go in the JSON body as `encryption_part` or `encryption_session`.
  - **Example:**
    ```json
    {
      "secret": "some_secret_value",
      "entropy": "user",
      "salt": "some_salt_value",
      "iterations": 1000,
      "length": 256,
      "digest": "sha256",
      "encryption_part": "part_value",
      "encryption_session": "session_value"
    }
    ```
- **Response:**
  - **Success:** HTTP `201 Created` with no body content.
  - **Failure:**
    - `400 Bad Request` if the request body is invalid.
    - `428 Precondition Required` (`OTP_MISSING`) if the project requires an eligible encryption session.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a `RegisterShareRequest` JSON payload.
  - The handler reads and validates the request data.
  - If valid, the handler registers the share using the `ShareApplication` service and returns `201 Created`.
  - To register on behalf of a user, send `POST /admin/preregister` with `X-API-Key`, `X-API-Secret`, `X-Auth-Provider`, and `X-User-ID`.

#### **1.2 Update Share**

- **Endpoint:** `PUT /shares`
- **Request:**
  - Mandatory header `Authorization` with access token and `X-API-Key` with project's api key
  - Mandatory header `X-Auth-Provider` and optional `X-Openfort-Provider` and `X-Openfort-Token-Type` for user authentication
  - Project encryption details go in the JSON body as `encryption_part` or `encryption_session`.
  - **Type:** `UpdateShareRequest`
  - **Example:**
    ```json
    {
      "secret": "updated_secret_value",
      "entropy": "project",
      "salt": "updated_salt_value",
      "iterations": 2000,
      "length": 512,
      "digest": "sha512",
      "encryption_part": "updated_part_value",
      "encryption_session": "updated_session_value"
    }
    ```
- **Response:**
  - **Type:** `UpdateShareResponse`
  - **Example:**
    ```json
    {
      "secret": "updated_secret_value",
      "entropy": "project",
      "salt": "updated_salt_value",
      "iterations": 2000,
      "length": 512,
      "digest": "sha512",
      "encryption_part": "updated_part_value",
      "encryption_session": "updated_session_value"
    }
    ```
  - **Success:** HTTP `200 OK` with the updated share details.
  - **Failure:**
    - `400 Bad Request` if the request body is invalid.
    - `428 Precondition Required` (`OTP_MISSING`) if the project requires an eligible encryption session.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends an `UpdateShareRequest` JSON payload.
  - The handler updates the share using the provided data.
  - Upon successful update, the handler returns the updated share details.

#### **1.3 Delete Share**

- **Endpoint:** `DELETE /shares`
- **Request:**
  - No request body required.
  - Mandatory header `Authorization` with access token and `X-API-Key` with project's api key
  - Mandatory header `X-Auth-Provider` and optional `X-Openfort-Provider` and `X-Openfort-Token-Type` for user authentication
  - On 2FA projects, deleting a project-encrypted share needs `X-Encryption-Session`: either the session of an OTP-verified read of that share, or the session that registered it. Either authorizes one delete within one minute.
- **Response:**
  - **Success:** HTTP `204 No Content` indicating the share was successfully deleted.
  - **Failure:**
    - `404 Not Found` if the share does not exist.
    - `428 Precondition Required` (`OTP_MISSING`) on a 2FA project without the session above.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to delete the share.
  - The handler calls the `ShareApplication` service to delete the share.
  - If the deletion is successful, it returns `204 No Content`.

#### **1.4 Get Share**

- **Endpoint:** `GET /shares`
- **Request:**
  - No request body required.
  - Mandatory header `Authorization` with access token and `X-API-Key` with project's api key
  - Mandatory header `X-Auth-Provider` and optional `X-Openfort-Provider` and `X-Openfort-Token-Type` for user authentication
  - Optional headers `X-Encryption-Part` and `X-Encryption-Session` to specify encryption details.
  - On a project with 2FA enabled, `X-Encryption-Part` is refused with `428 Precondition Required` (`OTP_MISSING`); use `X-Encryption-Session`.
- **Response:**
  - **Type:** `GetShareResponse`
  - **Example:**
    ```json
    {
      "secret": "some_secret_value",
      "entropy": "user",
      "salt": "some_salt_value",
      "iterations": 1000,
      "length": 256,
      "digest": "sha256",
      "encryption_part": "part_value",
      "encryption_session": "session_value"
    }
    ```
  - **Success:** HTTP `200 OK` with the share details.
  - **Failure:**
    - `404 Not Found` if the share is not found.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to retrieve share details.
  - The handler fetches and returns the share details in the response.

### **2. Project API Endpoints**

#### **2.1 Create Project**

- **Endpoint:** `POST /register`
- **Request:**
  - **Type:** `CreateProjectRequest`
  - **Example:**
    ```json
    {
      "name": "My Project",
      "generate_encryption_key": true
    }
    ```
- **Response:**
  - **Type:** `CreateProjectResponse`
  - **Example:**
    ```json
    {
      "id": "project_id",
      "name": "My Project",
      "api_key": "generated_api_key",
      "api_secret": "generated_api_secret",
      "encryption_part": "generated_encryption_part"
    }
    ```
  - **Success:** HTTP `201 Created` with the project details.
  - **Failure:**
    - `400 Bad Request` if the request body is invalid.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a `CreateProjectRequest` JSON payload.
  - The handler processes the request to create a new project.
  - The project details, including API keys and optionally an encryption part, are returned in the response.

#### **2.2 Get Project**

- **Endpoint:** `GET /project`
- **Request:**
  - No request body required.
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
- **Response:**
  - **Type:** `GetProjectResponse`
  - **Example:**
    ```json
    {
      "id": "project_id",
      "name": "My Project"
    }
    ```
  - **Success:** HTTP `200 OK` with the project details.
  - **Failure:**
    - `404 Not Found` if the project is not found.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to retrieve the project details.
  - The handler fetches and returns the project information in the response.

#### **2.3 Add Providers**

- **Endpoint:** `POST /project/providers`
- **Request:**
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
  - **Type:** `AddProvidersRequest`
  - **Example:**
    ```json
    {
      "providers": {
        "openfort": {
          "publishable_key": "openfort_publishable_key"
        },
        "custom": {
          "jwk": "custom_jwk",
          "pem": "custom_pem",
          "key_type": "rsa",
          "audience": "your-app-id",
          "issuer": "https://issuer.example.com"
        }
      }
    }
    ```
- **Response:**
  - **Type:** `AddProvidersResponse`
  - **Example:**
    ```json
    {
      "providers": [
        {
          "provider_id": "openfort_provider_id",
          "type": "openfort"
        },
        {
          "provider_id": "custom_provider_id",
          "type": "custom"
        }
      ]
    }
    ```
  - **Success:** HTTP `200 OK` with the list of added providers.
  - **Failure:**
    - `400 Bad Request` if the request body is invalid.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends an `AddProvidersRequest` JSON payload.
  - The handler processes the request to add providers to the project.
  - The response includes details of the added providers.

#### **2.4 Get Providers**

- **Endpoint:** `GET /project/providers`
- **Request:**
  - No request body required.
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
- **Response:**
  - **Type:** `GetProvidersResponse`
  - **Example:**
    ```json
    {
      "providers": [
        {
          "provider_id": "openfort_provider_id",
          "type": "openfort"
        },
        {
          "provider_id": "custom_provider_id",
          "type": "custom"
        }
      ]
    }
    ```
  - **Success:** HTTP `200 OK` with the list of providers.
  - **Failure:**
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to retrieve all providers associated with the project.
  - The handler fetches and returns the list of providers in the response.

#### **2.5 Get Provider**

- **Endpoint:** `GET /project/providers/{provider}`
- **Request:**
  - No request body required.
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
- **Response:**
  - **Type:** `GetProviderResponse`
  - **Example:**
    ```json
    {
      "provider_id": "custom_provider_id",
      "type": "custom",
      "jwk": "custom_jwk",
      "pem": "custom_pem",
      "key_type": "rsa"
    }
    ```
  - **Success:** HTTP `200 OK` with the provider details.
  - **Failure:**
    - `404 Not Found` if the provider is not found.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to retrieve details of a specific provider by its ID.
  - The handler fetches and returns the provider details.

#### **2.6 Update Provider**

- **Endpoint:** `PUT /project/providers/{provider}`
- **Request:**
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
  - **Type:** `UpdateProviderRequest`
  - **Example:**
    ```json
    {
      "publishable_key": "new_publishable_key",
      "jwk": "new_jwk",
      "pem": "new_pem",
      "key_type": "ecdsa"
    }
    ```
- **Response:**
  - **Success:** HTTP `200 OK` indicating the provider was updated successfully.
  - **Failure:**
    - `400 Bad Request` if the request body is invalid.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends an `UpdateProviderRequest` JSON payload with updated details for the provider.
  - The handler processes the request to update the provider’s configuration.
  - If successful, the handler returns a `200 OK`.

#### **2.7 Delete Provider**

- **Endpoint:** `DELETE /project/providers/{provider}`
- **Request:**
  - No request body required.
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
- **Response:**
  - **Success:** HTTP `200 OK` indicating the provider was successfully deleted.
  - **Failure:**
    - `404 Not Found` if the provider does not exist.
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to delete a provider by its ID.
  - The handler calls the `ProjectApplication` service to remove the provider from the project.
  - Upon successful deletion, it returns `200 OK`.

#### **2.8 Encrypt Project Shares**

- **Endpoint:** `POST /project/encrypt`
- **Request:**
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
  - **Type:** `EncryptBodyRequest`
  - **Example:**
    ```json
    {
      "encryption_part": "encryption_part_value"
    }
    ```
- **Response:**
  - **Success:** HTTP `200 OK` indicating the shares were successfully encrypted.
  - **Failure:**
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends an `EncryptBodyRequest` JSON payload to encrypt all project shares.
  - The handler processes the request and returns `200 OK` if encryption is successful.

#### **2.9 Register Encryption Session**

- **Endpoint:** `POST /project/encryption-session`
- **Request:**
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
  - **Type:** `RegisterEncryptionSessionRequest`
  - **Example:**
    ```json
    {
      "encryption_part": "encryption_part_value"
    }
    ```
- **Response:**
  - **Type:** `RegisterEncryptionSessionResponse`
  - **Example:**
    ```json
    {
      "session_id": "generated_session_id"
    }
    ```
  - **Success:** HTTP `200 OK` with the session ID.
  - **Failure:**
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a `RegisterEncryptionSessionRequest` JSON payload to register a session.
  - The handler processes the request and returns the generated session ID.

#### **2.10 Register Encryption Key**

- **Endpoint:** `POST /project/encryption-key`
- **Request:**
  - No request body required.
  - Mandatory headers `X-API-Key` with project's api key and `X-API-Secret` with project's api secret
- **Response:**
  - **Type:** `RegisterEncryptionKeyResponse`
  - **Example:**
    ```json
    {
      "encryption_part": "generated_encryption_part"
    }
    ```
  - **Success:** HTTP `200 OK` with the registered encryption part.
  - **Failure:**
    - `500 Internal Server Error` for any server-side issues.

- **How it Works:**
  - The client sends a request to register a new encryption key for the project.
  - The handler processes the request and returns the generated encryption part.

#### **2.11 Rotate Encryption Key**

Rotation takes two calls. `prepare` returns the project's half of a new key
and changes nothing else; `commit` re-encrypts every project-entropy share
under the new key and makes it current. The response to `prepare` is the
only copy of the new half, so nothing is replaced until the client proves
it received it by sending it back. Both calls are safe to retry.

- **Prepare:** `POST /project/rotate-encryption-key/prepare`
  - Mandatory headers `X-API-Key` and `X-API-Secret`
  - **Request:** `{"encryption_part": "current_encryption_part"}`
  - **Response:** `200 OK` `{"encryption_part": "new_encryption_part"}`
  - Preparing again replaces the pending key; the earlier new part is dead.
  - A pending key expires after 15 minutes.
- **Commit:** `POST /project/rotate-encryption-key/commit`
  - Mandatory headers `X-API-Key` and `X-API-Secret`
  - **Request:** `{"encryption_part": "current_encryption_part", "new_encryption_part": "new_encryption_part"}`
  - **Response:** `200 OK` `{"status": "committed"}`, or `{"status": "already_committed"}` when
    `new_encryption_part` is already current (a retry after a lost response).
- **Failures:**
  - `400 EC_INVALID`: a part does not match the current or the pending key.
  - `409 EC_NO_PENDING`: commit without a pending rotation.
  - `409 EC_ROTATION_EXPIRED`: the pending rotation expired; prepare again.
  - `409 EC_NOT_MIGRATED`: the project's key predates the current key-split
    scheme. Shield does not rotate such keys (see 2.15).
  - `409 EC_MISSING`: the project has no encryption key.
  - `409 EC_UNVERIFIABLE`: the key predates key checks and the project has no
    project share to verify the part against; register one share first.
  - `401 A_INVALID`: the API key or secret the request authenticated with was
    replaced by a concurrent API key or secret commit. Nothing changed; retry
    with the current credentials.
- **After a commit:**
  - The old part, and every encryption session registered with it, is
    rejected with `400 EC_INVALID`.
  - A share write that started before the commit and finishes after it is
    rejected with `409 EC_ROTATED`; retry it with the new part.
- **Key check:** Shield stores a check value (HMAC) of each project key and
  rejects a part that does not reconstruct it, instead of encrypting a share
  under a key nobody holds. A key created before key checks gets one on its
  first successful `prepare`, which proves the part against every project
  share; a `prepare` left to expire changes nothing else.
- **Keys without a key check:** share writes do not verify the part until
  the project has a key check, which only `prepare` creates. A
  project-entropy share written with another part before then is stored,
  and `prepare` fails with `400 EC_INVALID` until that share is removed from
  the database (deleting through the API keeps it).
- **Upgrades:** rotate only after every Shield replica runs this release. An
  older replica writes shares without the rotation guard.
- **Soft-deleted shares** are re-encrypted too, so they stay restorable.
- **Large projects:** commit re-encrypts every share in one transaction. If it
  can outlast `WRITE_TIMEOUT`, raise the timeout; a commit whose response is
  lost is completed by retrying it.

#### **2.12 Rotate API Key**

- **Prepare:** `POST /project/rotate-api-key/prepare`
  - Mandatory headers `X-API-Key` (current key) and `X-API-Secret`
  - **Response:** `200 OK` `{"api_key": "pending_api_key"}`
  - The current key keeps working. Preparing again replaces the pending key.
    A pending key expires after 15 minutes.
- **Commit:** `POST /project/rotate-api-key/commit`
  - Mandatory headers `X-API-Key` set to the **pending** key, and `X-API-Secret`
  - **Response:** `200 OK` `{"api_key": "pending_api_key", "status": "committed"}`. The
    previous key stops working. Repeating the commit with the now-current key
    returns `{"status": "current"}`.
- **Failures:**
  - `401 A_INVALID`: unknown or expired key, or wrong secret.
  - `409 A_PENDING_NOT_PROVEN`: commit sent with the current key while a rotation is pending.
  - `409 A_ROTATION_EXPIRED`: commit sent with the current key after the pending key expired.
  - `409 A_NO_PENDING`: the pending key was replaced by another prepare.
  - A prepare or commit authenticated with a key or secret that a concurrent
    API key or secret commit replaced returns `401 A_INVALID` and changes
    nothing.
- **Replicas:** `/project/*` rejects the old key immediately. Share routes
  cache API-key lookups for 60 seconds per Shield instance, so other replicas
  can accept the old key on those routes for up to 60 seconds.

#### **2.13 Rotate API Secret**

- **Prepare:** `POST /project/rotate-api-secret/prepare`
  - Mandatory headers `X-API-Key` and `X-API-Secret` (current secret)
  - **Response:** `200 OK` `{"api_secret": "pending_api_secret"}`
  - The current secret keeps working. Preparing again replaces the pending
    secret. A pending secret expires after 15 minutes. Shield stores only its
    bcrypt hash, like the current secret.
- **Commit:** `POST /project/rotate-api-secret/commit`
  - Mandatory headers `X-API-Key` (current key) and `X-API-Secret` set to the
    **pending** secret
  - **Response:** `200 OK` `{"status": "committed"}`. The previous secret stops
    working. Repeating the commit with the now-current secret returns
    `{"status": "current"}`. The response does not repeat the secret.
- **Failures:**
  - `401 A_INVALID`: unknown key, wrong or expired secret, or a key that a
    concurrent API key commit replaced. The pending secret authenticates only
    this commit route.
  - `409 A_PENDING_NOT_PROVEN`: commit sent with the current secret while a rotation is pending.
  - `409 A_ROTATION_EXPIRED`: commit sent with the current secret after the pending secret expired.
  - `409 A_NO_PENDING`: another prepare replaced the pending secret while this
    commit was in flight. A secret replaced before the commit fails with
    `401 A_INVALID`.
- **Replicas:** once the commit returns, every route on every replica rejects
  the old secret: the secret check does not use the API-key cache.
- **Requests in flight:** requests are checked against the current
  credentials and project state after their body is read, and credential,
  provider and key writes re-check them under the project row lock, in the
  same transaction as the write. A request refused this way returns
  `401 A_INVALID` and changes nothing.
- **With an API key rotation:** both commits lock the project row and each
  changes only its own credential, so key and secret rotations can be in
  flight at once. Commit the secret with whichever key is current.

#### **2.14 Disabled Projects**

- A disabled project gets `403 PJ_DISABLED` on every route that authenticates
  the project, the rotation commits included. `DELETE /project` still works.
  The checks in 2.13 also refuse a project disabled after a request
  authenticated, with `403 PJ_DISABLED`.
- **Disable:** `POST /internal/projects/disable`
- **Enable:** `POST /internal/projects/enable`
  - Mandatory header `X-Openfort-Service-Token`, matching `SHIELD_SERVICE_TOKEN`
    (at least 32 characters; unset or shorter, both routes return `401 A_INVALID`)
  - **Request:** `{"api_key": "project_api_key"}`
  - **Response:** `204 No Content`. Both are idempotent.
- **Failures:** `400` missing `api_key`, `401 A_INVALID` wrong token,
  `404 PJ_NOT_FOUND` unknown key.
- **Replicas:** `/project/*` and the other API-secret routes refuse a disabled
  project immediately. Share routes cache API-key lookups for 60 seconds per
  Shield instance, so other replicas can serve it for up to 60 seconds.

#### **2.15 Pre-migration Keys**

A project whose encryption key predates the current key-split scheme, and
has no successful row in `shld_shamir_migrations`, is unmigrated.

- Share requests no longer migrate these projects. Until a project is
  migrated, its encryption part is not checked: any well-formed part of the
  right length reads and writes its shares. Its key cannot be rotated
  (`409 EC_NOT_MIGRATED`).
- **Upgrades from v0.4.2:** a v0.4.2 replica still migrates an unmigrated
  project on a share request, and this release does not coordinate with that
  migration. While both releases serve traffic, make sure no unmigrated
  project is live, for example by disabling those projects (2.14) at least
  60 seconds before the rollout and enabling them after it, or switch all
  traffic at once.
- **Retiring pre-migration keys:** an unmigrated project with no project
  share, soft-deleted ones included, has nothing under its pre-migration
  key, so it can be recorded as migrated without re-encrypting anything. It
  then behaves like any migrated project without a key check (2.11): reads
  with another part fail with `400 EC_INVALID`, a project-entropy write with
  another part is stored until the project has a key check, and rotation
  works once it has a project share. Its other shares are not affected. Run
  this only after every replica runs this release. Eligible projects:

  ```sql
  SELECT ep.project_id
  FROM (SELECT DISTINCT project_id FROM shld_encryption_parts) ep
  WHERE NOT EXISTS (SELECT 1 FROM shld_shamir_migrations m
                    WHERE m.project_id = ep.project_id AND m.success)
    AND NOT EXISTS (SELECT 1 FROM shld_shares s JOIN shld_users u ON s.user_id = u.id
                    WHERE u.project_id = ep.project_id AND s.entropy = 'project');
  ```

  Record them in one `READ COMMITTED` transaction that first locks the
  unmigrated part rows. A share write that starts after the lock is rejected
  with `409 EC_ROTATED`; one already in flight commits first, and the insert
  then sees its share and skips the project. At `REPEATABLE READ` the insert
  does not see that share and records the project anyway, leaving the share
  under the old key. Before `COMMIT`, check that the insert's row count
  matches the list, less any project skipped that way:

  ```sql
  BEGIN ISOLATION LEVEL READ COMMITTED;
  SELECT ep.id FROM shld_encryption_parts ep
  WHERE NOT EXISTS (SELECT 1 FROM shld_shamir_migrations m
                    WHERE m.project_id = ep.project_id AND m.success)
  FOR UPDATE OF ep;
  INSERT INTO shld_shamir_migrations (id, project_id, success)
  SELECT gen_random_uuid()::text, ep.project_id, true
  FROM (SELECT DISTINCT project_id FROM shld_encryption_parts) ep
  WHERE NOT EXISTS (SELECT 1 FROM shld_shamir_migrations m
                    WHERE m.project_id = ep.project_id AND m.success)
    AND NOT EXISTS (SELECT 1 FROM shld_shares s JOIN shld_users u ON s.user_id = u.id
                    WHERE u.project_id = ep.project_id AND s.entropy = 'project');
  COMMIT;
  ```

  Never record a project that has a project share as migrated this way: the
  share stays under the old key and the project's part no longer reads it.
  Deleting the row undoes this only once every Shield instance has
  restarted, because each caches a project's migrated status. The behavior
  is tested in `internal/applications/apptest/retirelegacykey_db_test.go`.

#### **2.16 Upgrading from v0.4.2**

- **Database migration:** `shield server` applies pending migrations when
  it starts, and this release adds two indexes (`idx_shld_shares_user_id`,
  `idx_shld_users_project_id`). Run `shield db migrate` once before rolling
  out replicas: replicas that start together race on the index creation,
  and one can exit with a duplicate-relation error.
- **Without blocking writes:** the migration's `CREATE INDEX` blocks writes
  to `shld_shares` and `shld_users` while it builds. To avoid that, create
  both indexes by hand first, then migrate:

  ```sql
  CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_shld_shares_user_id ON shld_shares(user_id);
  CREATE INDEX CONCURRENTLY IF NOT EXISTS idx_shld_users_project_id ON shld_users(project_id);
  ```

  A failed or cancelled `CONCURRENTLY` build leaves an invalid index, which
  `IF NOT EXISTS` accepts as it is. Before migrating, check that both show
  `indisvalid = true`, and drop and recreate any that does not:

  ```sql
  SELECT c.relname, i.indisvalid
  FROM pg_index i JOIN pg_class c ON c.oid = i.indexrelid
  WHERE c.relname IN ('idx_shld_shares_user_id', 'idx_shld_users_project_id');
  ```

- Rotate keys only after every replica runs this release (2.11), and make
  sure no unmigrated project is live while both releases serve traffic
  (2.15).
