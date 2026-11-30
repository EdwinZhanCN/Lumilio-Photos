package service

import "server/internal/lumen"

var indexingTaskRuntimeRequirements = map[AssetIndexingTask][]string{
	AssetIndexingTaskSemanticImage:   {lumen.TaskSemanticImageEmbed},
	AssetIndexingTaskBioCLIP:         {lumen.TaskSpeciesClassify},
	AssetIndexingTaskOCR:             {lumen.TaskOCR},
	AssetIndexingTaskFaceRecognition: {lumen.TaskFaceRecognition},
}

// IsIndexingTaskRuntimeAvailable returns true if at least one healthy node
// supports all required tasks for the given indexing task.
func IsIndexingTaskRuntimeAvailable(svc lumen.Service, task AssetIndexingTask) bool {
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

// FilterRuntimeAvailableIndexingTasks filters the list to only tasks that
// have at least one healthy node supporting all required runtime tasks.
func FilterRuntimeAvailableIndexingTasks(tasks []AssetIndexingTask, svc lumen.Service) []AssetIndexingTask {
	available := make([]AssetIndexingTask, 0, len(tasks))
	for _, task := range tasks {
		if IsIndexingTaskRuntimeAvailable(svc, task) {
			available = append(available, task)
		}
	}
	return available
}
