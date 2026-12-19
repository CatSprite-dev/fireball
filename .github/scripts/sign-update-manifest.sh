#!/usr/bin/env bash
set +x
set -euo pipefail

dist=${1:?distribution directory required}
tag=${2:?release tag required}
repo=${3:?GitHub owner/repository required}
public_key=${4:?embedded public key path required}

if [[ ! "$tag" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$ ||
      ! "$repo" =~ ^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$ ]]; then
  echo "Invalid Fireball release tag or repository" >&2
  exit 1
fi

version=${tag#v}
mac="Fireball-Outcome-${version}-darwin-amd64-arm64.zip"
win="Fireball-Outcome-${version}-windows-amd64.exe"
prefix="https://github.com/${repo}/releases/download/${tag}/"
channel=stable
if [[ "$version" == *-* ]]; then channel=prerelease; fi

for path in "$dist/$mac" "$dist/$win" "$public_key"; do
  if [[ ! -f "$path" || ! -s "$path" || -L "$path" ]]; then
    echo "Missing or unexpected signing input: $path" >&2
    exit 1
  fi
done
if [[ ! "${FIREBALL_UPDATE_SEED:-}" =~ ^[A-Za-z0-9+/]{43}=$ ]]; then
  echo "FIREBALL_UPDATE_SEED must be standard base64 of the existing 32-byte Ed25519 seed" >&2
  exit 1
fi

# Закрытый seed не попадает ни в аргументы, ни в файлы публикуемых артефактов.
umask 077
scratch=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/fireball-sign.XXXXXXXX")
trap 'rm -rf -- "$scratch"' EXIT
printf '%s\n' "$FIREBALL_UPDATE_SEED" > "$scratch/seed.key"
unset FIREBALL_UPDATE_SEED

wails3 updater manifest \
  -version "$version" -channel "$channel" -url-prefix "$prefix" \
  -key "$scratch/seed.key" -output "$scratch/native.json" \
  "$dist/$mac" "$dist/$win"

# CLI Wails v3.0.0 выводит только первый GOARCH из имени. Указываем обе
# архитектуры универсального ZIP, сохраняя исходные подпись и дайджест.
# verify отдельно проверит байты; здесь запрещаем допустимый для него
# режим проверки только по дайджесту.
jq -e --arg mac "$mac" --arg win "$win" --arg prefix "$prefix" --arg version "$version" '
  def signed:
    .size > 0 and .size <= 134217728
    and .digestAlgo == "sha512" and (.digest | type == "string" and length > 0)
    and .signatureAlgo == "ed25519ph" and (.signature | type == "string" and length > 0)
    and .url == ($prefix + .filename);
  .artifacts |= map(.filename //= (.url | split("/") | last)) |
  if (.schemaVersion != 1 or .version != $version or
      ([.artifacts[].filename] | sort) != ([$mac, $win] | sort) or
      (all(.artifacts[]; signed) | not))
  then error("Unexpected or unsigned Fireball updater artifacts")
  else .artifacts |= map(
    if .filename == $mac then
      (.platform = "darwin" | .arch = "amd64"),
      (.platform = "darwin" | .arch = "arm64")
    else .platform = "windows" | .arch = "amd64"
    end
  )
  end
' "$scratch/native.json" > "$scratch/manifest.json"

wails3 updater verify -manifest "$scratch/manifest.json" -publickey "$public_key" -dir "$dist"

# Подписываем точные байты манифеста после заполнения архитектур:
# версия и ссылки не должны отделяться от подписанных артефактов.
wails3 updater sign -key "$scratch/seed.key" "$scratch/manifest.json" > "$scratch/manifest-signature.json"
rm -f -- "$scratch/seed.key"

jq -e --arg version "$version" '
  if length == 1 and (.[0] | .filename == "manifest.json" and .size > 0
    and .digestAlgo == "sha512" and (.digest | type == "string" and length > 0)
    and .signatureAlgo == "ed25519ph" and (.signature | type == "string" and length > 0))
  then {schemaVersion: 1, version: $version, artifacts: .}
  else error("Missing signature on the Fireball updater manifest")
  end
' "$scratch/manifest-signature.json" > "$scratch/envelope-check.json"
wails3 updater verify -manifest "$scratch/envelope-check.json" -publickey "$public_key" -dir "$scratch"

jq --rawfile manifest "$scratch/manifest.json" '
  {schemaVersion: 1, manifest: ($manifest | @base64), signature: .[0].signature}
' "$scratch/manifest-signature.json" > "$scratch/fireball-update-manifest.json"
mv -- "$scratch/fireball-update-manifest.json" "$dist/fireball-update-manifest.json"
