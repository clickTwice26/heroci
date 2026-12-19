package migrate

import "testing"

// FuzzConvert checks that every workflow Parse accepts converts into a
// valid hero.yml: Convert's promise is that gaps are reported, never
// written as a broken file.
func FuzzConvert(f *testing.F) {
	f.Add(ciWorkflow)
	f.Add("on: [push]\njobs:\n  a:\n    steps: [{run: make}]\n")
	f.Add("on:\n  push: { tags: ['v*'] }\nenv: { A: '${{ secrets.A }}' }\njobs:\n  a:\n    if: github.ref == 'refs/heads/x'\n    steps: [{uses: actions/cache@v4, with: {path: x, key: \"${{ hashFiles('y') }}\"}}]\n")
	f.Add("on:\n  push: { paths-ignore: ['**.md'] }\njobs:\n  a:\n    strategy: { matrix: { os: [a, b], include: [{os: c}], exclude: [{os: a}] } }\n    outputs: { v: '${{ steps.x.outputs.v }}' }\n    steps: [{run: 'echo v=1 >> $GITHUB_OUTPUT'}]\n  b:\n    needs: a\n    if: needs.a.outputs.v == '1'\n    steps: [{run: 'echo ${{ needs.a.outputs.v }}'}]\n")
	f.Add("name: x\non:\n  workflow_run: { workflows: [x], branches: [main] }\n  push:\njobs:\n  a:\n    if: github.event.workflow_run.conclusion == 'success'\n    steps: [{run: a}]\n")
	f.Fuzz(func(t *testing.T, data string) {
		w, err := Parse("ci.yml", []byte(data))
		if err != nil {
			return
		}
		if _, err := Convert([]*Workflow{w}); err != nil {
			t.Fatalf("%v\ninput:\n%s", err, data)
		}
	})
}

// FuzzCondition checks that a translated condition always compiles.
func FuzzCondition(f *testing.F) {
	f.Add("github.ref == 'refs/heads/main' && !failure()")
	f.Add("(matrix.os == 'linux' || inputs.x != 'y')")
	f.Fuzz(func(t *testing.T, gh string) {
		_, _ = condition(gh) // condition compiles its result; a panic or bad output fails here
	})
}
