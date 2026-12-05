# shellcheck shell=bash
# Sourced by the scripts that run the release step of ci.yml's release job.
#
# Needs python3 with PyYAML.

# release_publish_step prints the "run" block of the publish step in the ci.yml
# of the wow-build-tools checkout at $1. It fails unless there is exactly one
# such step and it ends with the publish command, so callers can append to it.
release_publish_step() {
	local script
	script=$(
		python3 -I - "$1/.github/workflows/ci.yml" "Run wbt release publish" <<'PY'
import sys
import yaml

with open(sys.argv[1]) as workflow:
    steps = yaml.safe_load(workflow)["jobs"]["release"]["steps"]
scripts = [step["run"] for step in steps if step.get("name") == sys.argv[2]]
if len(scripts) != 1:
    sys.exit(f"expected one release step named {sys.argv[2]!r}, found {len(scripts)}")
print(scripts[0].rstrip())
PY
	) || return 1

	# shellcheck disable=SC2016 # the step's text is matched, so nothing expands
	if [[ ${script} != *'release publish "${args[@]}"' ]]; then
		echo "the wbt release step must end with the publish command" >&2
		return 1
	fi
	printf '%s\n' "${script}"
}
