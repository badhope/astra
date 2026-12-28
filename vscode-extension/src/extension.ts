import path from 'node:path';
import * as vscode from 'vscode';

import { ChatProvider } from './chatProvider';
import type { SelectionContext } from './chatProvider';

let chatProvider: ChatProvider | undefined;

function currentSelection(): SelectionContext | undefined {
  const editor = vscode.window.activeTextEditor;
  if (!editor || editor.selection.isEmpty) {
    void vscode.window.showWarningMessage('请先在编辑器中选中一段文本');
    return undefined;
  }
  const text = editor.document.getText(editor.selection);
  if (!text.trim()) {
    void vscode.window.showWarningMessage('选中的内容为空');
    return undefined;
  }
  const relative = vscode.workspace.asRelativePath(editor.document.uri, false);
  return {
    text,
    fileName: relative || path.basename(editor.document.fileName) || '未命名文件',
    languageId: editor.document.languageId || 'text',
  };
}

export function activate(context: vscode.ExtensionContext): void {
  chatProvider = new ChatProvider(context);

  context.subscriptions.push(
    vscode.window.registerWebviewViewProvider('astra.chatView', chatProvider, {
      webviewOptions: { retainContextWhenHidden: true },
    })
  );

  const register = (command: string, handler: (...args: unknown[]) => unknown) => {
    context.subscriptions.push(vscode.commands.registerCommand(command, handler));
  };

  register('astra.openChat', async () => {
    await chatProvider?.focus();
  });

  register('astra.setApiKey', async () => {
    const key = await vscode.window.showInputBox({
      title: 'Astra：设置 API Key',
      prompt: '在 Astra 控制台 → API 密钥 创建密钥后粘贴到此处（保存在 VSCode SecretStorage）',
      password: true,
      ignoreFocusOut: true,
      placeHolder: 'sk-...',
    });
    if (key === undefined) return;
    const trimmed = key.trim();
    if (!trimmed) {
      void vscode.window.showWarningMessage('API Key 不能为空');
      return;
    }
    const result = await chatProvider?.saveApiKey(trimmed);
    if (result?.error) {
      void vscode.window.showWarningMessage(`API Key 已保存，但获取模型列表失败：${result.error}`);
    } else {
      const count = result?.modelsCount ?? 0;
      void vscode.window.showInformationMessage(`Astra API Key 已保存${count ? `，发现 ${count} 个可用模型` : ''}`);
    }
  });

  register('astra.clearApiKey', async () => {
    await chatProvider?.clearApiKey();
    void vscode.window.showInformationMessage('已清除保存的 Astra API Key');
  });

  register('astra.selectModel', async () => {
    await chatProvider?.selectModel();
  });

  register('astra.clearChat', async () => {
    await chatProvider?.clearChat();
    void vscode.window.showInformationMessage('Astra 对话已清空');
  });

  register('astra.explainSelection', async () => {
    const selection = currentSelection();
    if (!selection || !chatProvider) return;
    await chatProvider.askSelection(
      selection,
      '请解释下面这段代码的作用、关键流程和潜在注意点。'
    );
  });

  register('astra.reviewSelection', async () => {
    const selection = currentSelection();
    if (!selection || !chatProvider) return;
    await chatProvider.askSelection(
      selection,
      '请审查下面这段代码，指出潜在 bug、安全风险、边界条件和可改进点。'
    );
  });

  register('astra.askSelection', async () => {
    const selection = currentSelection();
    if (!selection || !chatProvider) return;
    const instruction = await vscode.window.showInputBox({
      title: 'Astra：提问选中内容',
      prompt: `已选中 ${selection.fileName}（${selection.text.length} 字符）`,
      placeHolder: '例如：这段代码为什么报错？',
      ignoreFocusOut: true,
    });
    if (instruction === undefined) return;
    await chatProvider.askSelection(selection, instruction.trim() || '请分析这段代码。');
  });
}

export function deactivate(): void {
  chatProvider?.dispose();
  chatProvider = undefined;
}
