import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/tool_fold.dart';
import 'package:sailry_mobile/l10n/strings.dart';

Map<String, dynamic> _call(String id, String name, String detail) => {
  'id': id,
  'name': name,
  'row': {
    'detail': {'text': detail},
  },
};

Future<BuildContext> _context(WidgetTester tester) async {
  late BuildContext captured;
  await tester.pumpWidget(
    MaterialApp(
      home: Builder(
        builder: (context) {
          captured = context;
          return const SizedBox.shrink();
        },
      ),
    ),
  );
  return captured;
}

void main() {
  testWidgets('a turn sums its work, counting a file read twice once', (
    tester,
  ) async {
    final context = await _context(tester);
    final calls = [
      _call('a', 'read_file', 'a.go'),
      _call('b', 'search_files', 'x'),
      _call('c', 'read_file', 'a.go'),
      _call('d', 'read_file', 'b.go'),
      _call('e', 'search_files', 'x'),
    ];
    final explored = toolSummary(context, calls, busy: false);
    expect(explored.label, tr('conversationExplored'));
    expect(
      explored.detail,
      [
        tr('conversationSummaryRead').replaceAll('{count}', '2'),
        tr('conversationSummarySearch').replaceAll('{count}', '2'),
      ].join(tr('conversationSummarySeparator')),
    );

    final working = toolSummary(context, [
      ...calls,
      _call('f', 'run_command', 'make'),
    ], busy: true);
    expect(working.label, tr('conversationWorking'));
    expect(
      working.detail,
      endsWith(tr('conversationSummaryCommand').replaceAll('{count}', '1')),
    );
  });

  testWidgets('steps fold by tool in the order each first ran', (tester) async {
    final calls = [
      _call('a', 'read_file', 'a.go'),
      _call('b', 'search_files', 'x'),
      _call('c', 'read_file', 'b.go'),
      null,
    ];
    final steps = [for (final (index, _) in calls.indexed) Text('step $index')];
    final folded = foldToolSteps(steps, calls, turn: 'turn');
    // The reads fold into one row; the search and the uncounted step keep
    // their own, after it.
    expect(folded, hasLength(3));
    expect(folded[0], isA<ToolKindGroup>());
    expect((folded[0] as ToolKindGroup).calls.map((call) => call['id']), [
      'a',
      'c',
    ]);
    expect((folded[1] as Text).data, 'step 1');
    expect((folded[2] as Text).data, 'step 3');

    await tester.pumpWidget(
      MaterialApp(
        home: Scaffold(body: Column(children: folded)),
      ),
    );
    // Closed, the reads' row names the latest file and counts both.
    expect(find.textContaining('×2'), findsOneWidget);
    expect(find.text('b.go'), findsOneWidget);
    expect(find.text('step 0'), findsNothing);

    await tester.tap(find.textContaining('×2'));
    await tester.pumpAndSettle();
    expect(find.text('step 0'), findsOneWidget);
    expect(find.text('step 2'), findsOneWidget);
  });
}
