#!/bin/sh
# Install a selected role's skills into a harness login folder.
#
# Skills are copied (never linked) under their kuke-<role>-<skill> names.
# CLEAN_SKILLS decides whether the kuke-* entries already in the skills folder
# are deleted first:
#   unset or empty  same as true
#   true            delete every kuke-* entry, then install this role's skills
#   false           keep other roles' kuke-* entries; install or overwrite ours
# Entries without the kuke- prefix are never changed. Role instructions are
# passed at launch for claude and codex, so nothing is written to their login
# folders; opencode-openrouter keeps linking AGENTS.md and opencode.json.
set -eu
if [ "$#" -ne 2 ]; then
    echo 'Usage: materialize-role.sh ROLE_DIR HARNESS_TARGET' >&2
    exit 1
fi
role_dir=$(CDPATH= cd -- "$1" && pwd)
harness=$2
for asset in AGENTS.md role.yaml; do
    if [ ! -f "$role_dir/$asset" ]; then
        echo "Missing role asset: $role_dir/$asset" >&2
        exit 1
    fi
done
: "${HOME:?HOME must identify the cell home}"
case "$HOME" in /*) ;; *) echo 'HOME must be absolute' >&2; exit 1 ;; esac

clean=${CLEAN_SKILLS:-true}
case "$clean" in
    true | false) ;;
    *) echo "CLEAN_SKILLS must be true or false, got: $clean" >&2; exit 1 ;;
esac

# Existing links to this checkout are idempotent; everything else is preserved.
check_link() {
    if [ -e "$2" ] || [ -L "$2" ]; then
        if [ ! -L "$2" ] || [ "$(readlink "$2")" != "$1" ]; then
            echo "Refusing to replace existing asset: $2" >&2
            exit 1
        fi
    fi
}
link_asset() {
    if [ ! -L "$2" ]; then
        mkdir -p "$(dirname -- "$2")"
        ln -s "$1" "$2"
    fi
}

policy=
case "$harness" in
    claude)
        config_dir=${CLAUDE_CONFIG_DIR:-$HOME/.claude}
        skills=$config_dir/skills
        ;;
    codex)
        config_dir=${CODEX_HOME:-$HOME/.codex}
        skills=$HOME/.agents/skills
        ;;
    opencode-openrouter)
        config_dir=${XDG_CONFIG_HOME:-$HOME/.config}/opencode
        policy=$config_dir/AGENTS.md
        skills=$HOME/.agents/skills
        settings=${OPENCODE_CONFIG:-$config_dir/opencode.json}
        ;;
    *) echo 'Expected claude, codex, or opencode-openrouter' >&2; exit 1 ;;
esac
case "$config_dir" in /*) ;; *) echo 'Configuration directory must be absolute' >&2; exit 1 ;; esac

# Preflight everything before changing anything.
for skill in "$role_dir"/skills/*; do
    [ -d "$skill" ] || continue
    name=$(basename -- "$skill")
    case "$name" in
        kuke-*) ;;
        *) echo "Role skill names must start with kuke-: $skill" >&2; exit 1 ;;
    esac
    if [ ! -f "$skill/SKILL.md" ]; then
        echo "Missing skill instructions: $skill/SKILL.md" >&2
        exit 1
    fi
done
if [ -n "$policy" ]; then
    check_link "$role_dir/AGENTS.md" "$policy"
fi
if [ "$harness" = opencode-openrouter ] && [ -f "$role_dir/config/opencode.json" ]; then
    case "$settings" in /*) ;; *) echo 'OPENCODE_CONFIG must be absolute' >&2; exit 1 ;; esac
    check_link "$role_dir/config/opencode.json" "$settings"
fi

# One install at a time per skills folder. The lock and the temporary names
# start with a dot, so neither is a kuke-* entry.
mkdir -p "$skills"
lock=$skills/.kuke-install.lock
if command -v flock >/dev/null 2>&1; then
    exec 9>>"$lock"
    flock 9
else
    # No flock (e.g. macOS): a lock directory, removed on exit.
    tries=0
    until mkdir "$lock.d" 2>/dev/null; do
        tries=$((tries + 1))
        if [ "$tries" -ge 120 ]; then
            echo "Timed out waiting for $lock.d; remove it if no install is running" >&2
            exit 1
        fi
        sleep 1
    done
    trap 'rmdir "$lock.d" 2>/dev/null || true' EXIT
    trap 'exit 1' HUP INT TERM
fi

# Leftovers of an interrupted run of this script.
for leftover in "$skills"/.kuke-new.* "$skills"/.kuke-old.*; do
    if [ -e "$leftover" ] || [ -L "$leftover" ]; then
        rm -rf -- "$leftover"
    fi
done

if [ "$clean" = true ]; then
    for entry in "$skills"/kuke-*; do
        if [ -L "$entry" ]; then
            rm -f -- "$entry"
        elif [ -e "$entry" ]; then
            rm -rf -- "$entry"
        fi
    done
fi

for skill in "$role_dir"/skills/*; do
    [ -d "$skill" ] || continue
    name=$(basename -- "$skill")
    dest=$skills/$name
    new=$skills/.kuke-new.$name.$$
    old=$skills/.kuke-old.$name.$$
    cp -R -L -- "$skill" "$new"
    if [ -L "$dest" ]; then
        # Unlink; never write through a link into its target.
        rm -f -- "$dest"
    elif [ -e "$dest" ]; then
        mv -- "$dest" "$old"
    fi
    mv -- "$new" "$dest"
    rm -rf -- "$old"
done

if [ -n "$policy" ]; then
    link_asset "$role_dir/AGENTS.md" "$policy"
fi
if [ "$harness" = opencode-openrouter ] && [ -f "$role_dir/config/opencode.json" ]; then
    link_asset "$role_dir/config/opencode.json" "$settings"
fi
if [ -n "$policy" ]; then
    printf 'Role instructions: %s\n' "$policy"
fi
printf 'Role skills: %s (CLEAN_SKILLS=%s)\n' "$skills" "$clean"
