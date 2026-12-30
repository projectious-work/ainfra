package ansible

import (
	"context"
	"path/filepath"

	childexec "github.com/projectious-work/ainfra/internal/exec"
)

// SyntaxCheck parses one contained playbook with ansible-playbook. It uses an
// inline local inventory and never connects to or changes a host.
func (adapter Adapter) SyntaxCheck(ctx context.Context, root, directory, playbook string,
	policy childexec.IOPolicy,
) (childexec.Result, error) {
	if err := requireDirectory(root, directory); err != nil {
		return childexec.Result{}, err
	}
	if err := requireFile(root, filepath.Join(directory, playbook)); err != nil {
		return childexec.Result{}, err
	}
	return adapter.execute(ctx, root, directory,
		[]string{"--syntax-check", "--inventory", "localhost,", playbook}, policy)
}
