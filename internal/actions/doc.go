// Package actions runs GitHub Actions' marketplace actions in heroci jobs:
// a step `uses: owner/repo@ref` with `with:` inputs.
//
// An action is fetched with git into a cache shared by the machine's
// jobs, keyed by the commit its ref resolved to; the log says which, so
// every run shows the exact code it ran. Composite, Node and Docker
// actions are supported, with the parts of GitHub's runtime they rely on:
// INPUT_* variables, GITHUB_* variables, the $GITHUB_OUTPUT, $GITHUB_ENV
// and $GITHUB_PATH files, and the ::add-mask:: command. ${{ }} in an
// action's own files is evaluated with the contexts actions use (inputs,
// env, github, runner, steps); anything else fails the step with a clear
// error rather than running with a guess.
package actions
