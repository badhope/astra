package model

import "errors"

// ListActiveXjAgentTasksByProjectAny 返回项目内所有排队/运行/等待审批的任务，用于按分支计算占用。
func ListActiveXjAgentTasksByProjectAny(projectId int) ([]*XjAgentTask, error) {
	if DB == nil || projectId <= 0 {
		return nil, nil
	}
	var list []*XjAgentTask
	err := DB.Where("project_id = ? AND status IN ?", projectId, []string{"queued", "running", "waiting_approval"}).
		Order("id ASC").Find(&list).Error
	return list, err
}

func UpdateXjAgentTaskMergeFields(id int, fields map[string]any) error {
	if DB == nil || id <= 0 {
		return errors.New("参数无效")
	}
	return DB.Model(&XjAgentTask{}).Where("id = ?", id).Updates(fields).Error
}

// ClearXjAgentWorktreeTasks 在放弃/清理分支工作树后，把指向该工作树的任务统一解除绑定并标记 discarded。
func ClearXjAgentWorktreeTasks(projectId int, worktree string) error {
	if DB == nil || projectId <= 0 || worktree == "" {
		return nil
	}
	return DB.Model(&XjAgentTask{}).
		Where("project_id = ? AND worktree = ? AND merge_status != ?", projectId, worktree, "merged").
		Updates(map[string]any{"worktree": "", "merge_status": "discarded", "merge_conflict_json": ""}).Error
}
