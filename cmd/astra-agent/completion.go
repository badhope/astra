package main

import (
	"errors"
	"fmt"
	"strings"
)

var cliCompletions = []struct{ name, desc string }{
	{"login", "登录并保存访问令牌"},
	{"tui", "进入交互式终端会话"},
	{"run", "创建任务并等待结果"},
	{"exec", "非交互执行（脚本/CI）"},
	{"status", "查看任务详情"},
	{"tasks", "列出最近任务"},
	{"stop", "停止任务"},
	{"resume", "断点续跑失败/已停止的任务"},
	{"approve", "审批任务中的写操作/命令"},
	{"answer", "回答 Agent 的提问"},
	{"projects", "管理项目工作区"},
	{"checkpoints", "列出任务检查点"},
	{"diff", "查看或应用任务检查点差异"},
	{"completion", "输出 shell 自动补全脚本"},
	{"ide", "生成 VS Code tasks.json"},
	{"ci", "CI 任务辅助命令"},
	{"version", "查看版本"},
	{"help", "查看帮助"},
}

func cmdCompletion(args []string) error {
	shell := ""
	if len(args) > 0 {
		shell = strings.ToLower(strings.TrimSpace(args[0]))
	}
	switch shell {
	case "bash":
		fmt.Print(bashCompletionScript)
	case "zsh":
		fmt.Print(zshCompletionScript)
	case "fish":
		fmt.Print(fishCompletionScript)
	case "":
		return errors.New("用法：astra-agent completion <bash|zsh|fish>")
	default:
		return fmt.Errorf("不支持的 shell：%s（可选 bash、zsh、fish）", shell)
	}
	return nil
}

const bashCompletionScript = `# bash completion for astra-agent
_astra_agent_completions() {
  local cur prev words cword
  _init_completion -n = 2>/dev/null || {
    COMPREPLY=()
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[COMP_CWORD-1]}"
  }
  local commands="login tui run exec status tasks stop resume approve answer projects checkpoints diff completion ide ci version help"
  local global_opts="-h --help -v --version --json"

  case "${prev}" in
    --mode)
      COMPREPLY=( $(compgen -W "plan edit build guarded yolo" -- "${cur}") ); return 0 ;;
    --decision)
      COMPREPLY=( $(compgen -W "approve deny" -- "${cur}") ); return 0 ;;
    --against)
      COMPREPLY=( $(compgen -W "current" -- "${cur}") ); return 0 ;;
    completion)
      COMPREPLY=( $(compgen -W "bash zsh fish" -- "${cur}") ); return 0 ;;
    -h|--help|-v|--version)
      return 0 ;;
  esac

  if [[ ${COMP_CWORD} -eq 1 ]]; then
    COMPREPLY=( $(compgen -W "${commands}" -- "${cur}") )
    return 0
  fi

  case "${COMP_WORDS[1]}" in
    run|exec)
      COMPREPLY=( $(compgen -W "--project --model --group --mode --max-cost --timeout --goal --acceptance --allow-domain --json --no-wait --title --prompt-file --context-file ${global_opts}" -- "${cur}") ) ;;
    diff)
      COMPREPLY=( $(compgen -W "--checkpoint --against --apply --dir --stat --json" -- "${cur}") ) ;;
    checkpoints|status|stop|approve|answer|open)
      COMPREPLY=( $(compgen -W "--json" -- "${cur}") ) ;;
    tui)
      COMPREPLY=( $(compgen -W "--project --model --group --mode --timeout" -- "${cur}") ) ;;
    tasks)
      COMPREPLY=( $(compgen -W "--json" -- "${cur}") ) ;;
    *)
      COMPREPLY=( $(compgen -W "${global_opts}" -- "${cur}") ) ;;
  esac
}
complete -F _astra_agent_completions astra-agent
`

const zshCompletionScript = `#compdef astra-agent

_astra_agent() {
  local -a commands
  commands=(
    'login:登录并保存访问令牌'
    'tui:进入交互式终端会话'
    'run:创建任务并等待结果'
    'exec:非交互执行（脚本/CI）'
    'status:查看任务详情'
    'tasks:列出最近任务'
    'stop:停止任务'
    'resume:断点续跑失败/已停止的任务'
    'approve:审批任务中的写操作/命令'
    'answer:回答 Agent 的提问'
    'projects:管理项目工作区'
    'checkpoints:列出任务检查点'
    'diff:查看或应用任务检查点差异'
    'completion:输出 shell 自动补全脚本'
    'ide:生成 VS Code tasks.json'
    'ci:CI 任务辅助命令'
    'version:查看版本'
    'help:查看帮助'
  )

  if (( CURRENT == 2 )); then
    _describe 'command' commands
    return
  fi

  case "$words[2]" in
    completion)
      _values 'shell' bash zsh fish ;;
    run|exec)
      _arguments -s \
        '--project[绑定项目工作区]:id:' \
        '--model[模型名称]:model:' \
        '--group[模型分组]:group:' \
        '--mode[权限模式]:mode:(plan edit build guarded yolo)' \
        '--max-cost[单任务金额上限]:yuan:' \
        '--timeout[等待秒数]:seconds:' \
        '--goal[Goal 目标]:goal:' \
        '--acceptance[Goal 验收标准]:criteria:' \
        '*--allow-domain[额外允许域名]:domain:' \
        '--context-file[附带上下文文件]:file:_files' \
        '--prompt-file[从文件读取任务描述]:file:_files' \
        '--no-wait[创建后立即返回]' \
        '--json[输出 JSON]' \
        '--title[任务标题]:title:' \
        '*:prompt:'
      ;;
    diff)
      _arguments -s \
        '--checkpoint[基准检查点 ID]:checkpoint:' \
        '--against[对比目标（current 或检查点 ID）]:target:' \
        '--apply[应用到本地目录]' \
        '--dir[本地目录]:dir:_files -/' \
        '--stat[仅输出统计摘要]' \
        '--json[输出 JSON]' \
        '1:task id:'
      ;;
    tui)
      _arguments -s \
        '--project[项目工作区 ID]:id:' \
        '--model[模型名称]:model:' \
        '--group[模型分组]:group:' \
        '--mode[权限模式]:mode:(plan edit build guarded yolo)' \
        '--timeout[等待任务秒数]:seconds:'
      ;;
    approve)
      _arguments -s '--decision[审批结果]:decision:(approve deny)' '--remember[对当前任务记住选择]' '1:task id:'
      ;;
    checkpoints|status|tasks)
      _arguments -s '--json[输出 JSON]' '1:task id:'
      ;;
    *)
      _arguments -s '(-h --help)'{-h,--help}'[查看帮助]' '(-v --version)'{-v,--version}'[查看版本]'
      ;;
  esac
}

compdef _astra_agent astra-agent
`

const fishCompletionScript = `# fish completion for astra-agent
complete -c astra-agent -f

for cmd_desc in \
  'login:登录并保存访问令牌' \
  'tui:进入交互式终端会话' \
  'run:创建任务并等待结果' \
  'exec:非交互执行（脚本/CI）' \
  'status:查看任务详情' \
  'tasks:列出最近任务' \
  'stop:停止任务'
    'resume:断点续跑失败/已停止的任务' \
  'approve:审批任务中的写操作/命令' \
  'answer:回答 Agent 的提问' \
  'projects:管理项目工作区' \
  'checkpoints:列出任务检查点' \
  'diff:查看或应用任务检查点差异' \
  'completion:输出 shell 自动补全脚本' \
  'ide:生成 VS Code tasks.json' \
  'ci:CI 任务辅助命令' \
  'version:查看版本' \
  'help:查看帮助'
  set -l cmd (string split ':' $cmd_desc)[1]
  set -l desc (string join ':' (string split ':' $cmd_desc)[2..-1])
  complete -c astra-agent -n '__fish_use_subcommand' -a $cmd -d "$desc"
end

complete -c astra-agent -n '__fish_seen_subcommand_from completion' -a 'bash zsh fish'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l project -r -d '绑定项目工作区 ID'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l model -r -d '模型名称'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l group -r -d '模型分组'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l mode -r -a 'plan edit build guarded yolo' -d '权限模式'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l max-cost -r -d '单任务金额上限（元）'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l timeout -r -d '等待秒数'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l goal -r -d 'Goal 目标'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l acceptance -r -d 'Goal 验收标准'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l allow-domain -r -d '额外允许域名'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l context-file -r -F -d '上下文文件'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l prompt-file -r -F -d '任务描述文件'
complete -c astra-agent -n '__fish_seen_subcommand_from run' -l no-wait -d '创建后立即返回'
complete -c astra-agent -n '__fish_seen_subcommand_from run exec' -l json -d '输出 JSON'
complete -c astra-agent -n '__fish_seen_subcommand_from diff' -l checkpoint -r -d '基准检查点 ID'
complete -c astra-agent -n '__fish_seen_subcommand_from diff' -l against -r -d '对比目标（current 或检查点 ID）'
complete -c astra-agent -n '__fish_seen_subcommand_from diff' -l apply -d '应用到本地目录'
complete -c astra-agent -n '__fish_seen_subcommand_from diff' -l dir -r -F -d '本地目录'
complete -c astra-agent -n '__fish_seen_subcommand_from diff' -l stat -d '仅输出统计摘要'
complete -c astra-agent -n '__fish_seen_subcommand_from diff' -l json -d '输出 JSON'
complete -c astra-agent -n '__fish_seen_subcommand_from tui' -l project -r -d '项目工作区 ID'
complete -c astra-agent -n '__fish_seen_subcommand_from tui' -l model -r -d '模型名称'
complete -c astra-agent -n '__fish_seen_subcommand_from tui' -l group -r -d '模型分组'
complete -c astra-agent -n '__fish_seen_subcommand_from tui' -l mode -r -a 'plan edit build guarded yolo' -d '权限模式'
complete -c astra-agent -n '__fish_seen_subcommand_from approve' -l decision -r -a 'approve deny' -d '审批结果'
complete -c astra-agent -n '__fish_seen_subcommand_from approve' -l remember -d '对当前任务记住选择'
complete -c astra-agent -n '__fish_seen_subcommand_from resume' -l extra-steps -r -d '追加步数（1-30）'
complete -c astra-agent -n '__fish_seen_subcommand_from resume' -l timeout -r -d '等待秒数'
complete -c astra-agent -n '__fish_seen_subcommand_from status tasks checkpoints resume' -l json -d '输出 JSON'
complete -c astra-agent -n '__fish_seen_subcommand_from help version' -s h -l help -d '帮助'
`
