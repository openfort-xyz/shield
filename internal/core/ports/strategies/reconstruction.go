package strategies

import "github.com/openfort-xyz/shield/internal/core/domain/project"

type Reconstructor interface {
	Reconstruct(storedPart project.StoredPart, projectPart project.ProjectPart) (string, error)
}

type ReconstructionStrategy interface {
	Split(key string) (project.StoredPart, project.ProjectPart, error)
	Reconstructor
}
