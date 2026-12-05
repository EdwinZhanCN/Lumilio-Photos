package indexing

import "server/internal/lumen"

var indexingTaskRuntimeRequirements = map[Task][]string{
	TaskSemanticImage:   {lumen.TaskSemanticImageEmbed},
	TaskBioCLIP:         {lumen.TaskSpeciesClassify},
	TaskOCR:             {lumen.TaskOCR},
	TaskFaceRecognition: {lumen.TaskFaceRecognition},
}

// IsTaskRuntimeAvailable returns true if at least one healthy node
// supports all required tasks for the given indexing task.
func IsTaskRuntimeAvailable(svc lumen.Service, task Task) bool {
	if svc == nil {
		return false
	}
	requiredTasks, ok := indexingTaskRuntimeRequirements[task]
	if !ok {
		return false
	}
	for _, rt := range requiredTasks {
		if !svc.IsTaskAvailable(rt) {
			return false
		}
	}
	return true
}
