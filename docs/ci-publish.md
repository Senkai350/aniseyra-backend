# CI publishing

Use an isolated random RELEASE_UPLOAD_TOKEN (at least 32 characters) in the backend
and a GitHub Actions secret of the same name. Store the HTTPS origin as RELEASE_SERVER_URL.
No GitHub credentials or KeyGate administrative token are needed in the app.

Example Bash steps after producing signed installers:

~~~bash
set -euo pipefail
version="${GITHUB_REF_NAME#v}"
draft=$(curl --fail-with-body --silent --show-error \
  -X POST "$RELEASE_SERVER_URL/api/v1/releases" \
  -H "Authorization: Bearer $RELEASE_UPLOAD_TOKEN" \
  -H "Content-Type: application/json" \
  -d "$(jq -nc --arg v "$version" --arg notes "$(cat PATCHNOTES.md)" \
    '{version:$v,patchNotes:$notes,description:"AniSeyra release"}')")
id=$(jq -er '.id' <<< "$draft")
curl --fail-with-body --silent --show-error \
  -X POST "$RELEASE_SERVER_URL/api/v1/releases/$id/builds?platform=android&architecture=arm64&kind=apk&fileName=aniseyra.apk" \
  -H "Authorization: Bearer $RELEASE_UPLOAD_TOKEN" \
  -H "Content-Type: application/octet-stream" \
  --data-binary @aniseyra.apk
# Upload each Windows/Linux build similarly, with the corresponding platform/kind.
# Add the Tauri updater signature via X-Update-Signature for signed desktop updates.
curl --fail-with-body --silent --show-error \
  -X POST "$RELEASE_SERVER_URL/api/v1/releases/$id/publish" \
  -H "Authorization: Bearer $RELEASE_UPLOAD_TOKEN"
~~~

The draft must be created once. Pass its ID to parallel platform build jobs or
aggregate all their artifacts in one publishing job. Publish only after every
required platform has succeeded. Duplicate release versions/build variants return
409; recover by looking up the existing draft via GET /api/v1/releases?all=true.
Never use a published release as an upload destination. Sign the installers/APKs
before uploading. The server stores hashes and optional updater signatures, but
does not itself sign installers or verify their platform-specific signature.
