/**
 * Sync the workflow-managed release labels on a PR.
 *
 * Sourced from wow-build-tools (not the PR branch). Pass `labels` as an array
 * of the labels that should be present; pass an empty array to remove all
 * workflow-managed labels (validation failure).
 */
const WORKFLOW_LABELS = [
  "squash-valid",
  "rebase-valid",
  "release:major",
  "release:minor",
  "release:patch",
  "release:no-release",
  "major",
  "minor",
  "patch",
  "no-release",
];

module.exports = async ({ github, context, prNumber, labels = [] }) => {
  const { owner, repo } = context.repo;
  const desired = labels.filter(Boolean);

  const existing = (
    await github.rest.issues.listLabelsOnIssue({
      owner,
      repo,
      issue_number: prNumber,
    })
  ).data
    .map((l) => l.name)
    .filter((name) => WORKFLOW_LABELS.includes(name));

  for (const name of existing.filter((l) => !desired.includes(l))) {
    await github.rest.issues.removeLabel({
      owner,
      repo,
      issue_number: prNumber,
      name,
    });
  }

  const toAdd = desired.filter((l) => !existing.includes(l));
  if (toAdd.length > 0) {
    await github.rest.issues.addLabels({
      owner,
      repo,
      issue_number: prNumber,
      labels: toAdd,
    });
  }
};
