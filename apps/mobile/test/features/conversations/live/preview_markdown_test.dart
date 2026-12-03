import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/task.dart';

void main() {
  test('cleanPreviewMarkdown strips headings, emphasis, code, and links', () {
    expect(
      cleanPreviewMarkdown('## 确认发现 **低**（仅在外部调用方传入空权限时）'),
      '确认发现 低（仅在外部调用方传入空权限时）',
    );
    expect(
      cleanPreviewMarkdown('[#T-17](example-task://17) 复审发现一项低风险问题'),
      '#T-17 复审发现一项低风险问题',
    );
    expect(
      cleanPreviewMarkdown('# Aula 只读复核报告 **结论：未确认仍存在绕过** `auth.go`'),
      'Aula 只读复核报告 结论：未确认仍存在绕过 auth.go',
    );
    expect(cleanPreviewMarkdown('普通聊天消息，无需改动'), '普通聊天消息，无需改动');
  });
}
