import 'dart:convert';

import 'package:flutter_test/flutter_test.dart';
import 'package:sailry_mobile/features/conversations/live/transcript_index.dart';

Map<String, dynamic> row(String entry, String data) => {
  'source': {'entry': entry, 'index': 0},
  'draft': false,
  'part': {'kind': 'text', 'data': data},
  'text_offset': 0,
  'text_last': true,
  'work': false,
};

Map<String, dynamic> fixture() => {
  'snapshot': {
    'page': {
      'runs': [
        {'turn': 'primary', 'kind': 'task', 'worktree': 'primary-tree'},
        {
          'turn': 'first-guide',
          'kind': 'task',
          'joined': 'primary',
          'worktree': 'first-tree',
        },
        {
          'turn': 'second-guide',
          'kind': 'task',
          'joined': 'primary',
          'worktree': 'second-tree',
        },
      ],
      'entries': [
        {
          'id': 'early',
          'turn': 'primary',
          'author': 'assistant',
          'parts': [
            {'kind': 'text', 'data': 'Early answer'},
          ],
        },
        {
          'id': 'answer',
          'turn': 'primary',
          'author': 'assistant',
          'parts': [
            {'kind': 'text', 'data': 'Current answer'},
          ],
        },
      ],
    },
  },
  'timeline': ['primary'],
  'segments': {
    'primary': [
      {
        'inputs': [
          {
            'turn': 'primary',
            'message': {'text': 'Original task'},
            'canonical': true,
          },
        ],
        'rows': [row('early', 'Early answer')],
      },
      {
        'inputs': [
          {
            'turn': 'second-guide',
            'message': {
              'text': '  Guidance 中文 🙂\nOriginal spacing  ',
              'references': [
                {'target': 'project', 'label': 'Captured project'},
              ],
            },
            'attachments': [
              {
                'id': 'image',
                'spec': {'name': 'original.png', 'worktree': 'second-tree'},
              },
            ],
            'canonical': true,
          },
          {
            'turn': 'first-guide',
            'message': {'text': 'Later canonical input'},
            'canonical': true,
          },
        ],
        'rows': [row('answer', 'Current answer')],
      },
    ],
  },
};

void main() {
  test('keeps Client segments and input identities', () {
    final view = fixture();
    final before = jsonEncode(view);
    final index = TranscriptIndex(view);
    expect(index.runs.length, 3);
    expect(index.timeline.map((run) => run['turn']), ['primary']);
    expect(index.latest, same(index.timeline.single));
    final segments = index.segmentsOf('primary');
    expect(segments.length, 2);
    expect(segments.first.inputs.map((input) => input.turn), ['primary']);
    expect(segments.first.rows.single.$3['data'], 'Early answer');
    final inputs = segments.last.inputs;
    expect(inputs.map((input) => input.turn), ['second-guide', 'first-guide']);
    expect(inputs.first.text, '  Guidance 中文 🙂\nOriginal spacing  ');
    expect(inputs.first.references, [
      {'target': 'project', 'label': 'Captured project'},
    ]);
    expect(inputs.first.attachments, [
      {
        'id': 'image',
        'spec': {'name': 'original.png', 'worktree': 'second-tree'},
      },
    ]);
    expect(inputs.every((input) => input.canonical), isTrue);
    expect(index.canEdit('primary'), isTrue);
    expect(inputs.any((input) => index.canEdit(input.turn)), isFalse);
    expect(index.canEdit('missing'), isFalse);
    expect(index.worktree(inputs.first.turn, {}), 'second-tree');
    expect(segments.last.rows.single.$3['data'], 'Current answer');
    expect(index.segmentsOf('first-guide'), isEmpty);
    expect(jsonEncode(view), before);
  });

  Map<String, dynamic> tool(
    String kind,
    String id, [
    String name = 'read_file',
  ]) => {
    'kind': kind == 'tool_skipped' ? 'resource' : kind,
    'data': {'id': id, 'name': name, if (kind == 'tool_skipped') 'type': kind},
  };

  test('live and cached skips hide only the matching source across inputs', () {
    final call = tool('tool_call', 'a');
    final skip = tool('tool_skipped', 'a');
    const source = {'entry': 'calls', 'index': 0};
    const other = {'entry': 'calls', 'index': 1};
    const failure = {
      'turn': 'primary',
      'source': other,
      'response': {'entry': 'results', 'index': 1},
      'state': 'failed',
    };
    for (final live in [true, false]) {
      final results = {
        'id': 'results',
        'turn': 'primary',
        'parts': [skip, tool('tool_result', 'b')],
      };
      final view = {
        'snapshot': {
          'page': {
            'entries': [
              {
                'id': 'calls',
                'turn': 'primary',
                'parts': [call, tool('tool_call', 'b')],
              },
              {
                'id': 'side',
                'turn': 'primary',
                'branch': 'side',
                'parts': [call],
              },
              {
                'id': 'old',
                'turn': 'previous',
                'parts': [call],
              },
              {
                'id': 'different',
                'turn': 'primary',
                'parts': [tool('tool_call', 'a', 'edit_file')],
              },
              if (!live) results,
            ],
          },
          if (live) 'drafts': [results],
        },
        'calls': [
          {'turn': 'primary', 'source': source, 'state': 'running'},
          failure,
        ],
        'segments': {
          'primary': [
            {
              'rows': [
                {'source': source, 'end': 1},
                {'source': other, 'end': 2},
              ],
            },
            {
              'rows': [
                if (live)
                  {
                    'source': {'entry': 'results', 'index': 0},
                    'draft': true,
                    'part': skip,
                  },
              ],
            },
          ],
        },
      };
      final before = jsonEncode(view);
      final index = live ? TranscriptIndex(view) : transcriptIndex(before);
      final segments = index.segmentsOf('primary');
      expect(segments.first.rows.single.$2, 1);
      expect(segments.last.rows, isEmpty);
      expect(index.call('calls', 0), isNull);
      expect(index.call('calls', 1), failure);
      expect(index.callsOf('primary'), [failure]);
      expect(index.calls, [failure]);
      expect(jsonEncode(view), before);
    }
  });

  test('skips never guess among duplicate, mismatched or later calls', () {
    final parts = [
      tool('tool_call', 'duplicate'),
      tool('tool_call', 'duplicate'),
      tool('tool_skipped', 'duplicate'),
      tool('tool_call', 'failed'),
      tool('tool_result', 'failed'),
      tool('tool_skipped', 'failed'),
      tool('tool_skipped', 'later'),
      tool('tool_call', 'later'),
    ];
    final index = TranscriptIndex({
      'snapshot': {
        'page': {
          'entries': [
            {'id': 'current', 'turn': 'primary', 'parts': parts},
          ],
        },
      },
      'segments': {
        'primary': [
          {
            'rows': [
              for (var i = 0; i < parts.length; i++)
                {
                  'source': {'entry': 'current', 'index': i},
                  'end': i + 1,
                },
            ],
          },
        ],
      },
    });
    expect(index.segmentsOf('primary').single.rows.map((row) => row.$2), [
      0,
      1,
      3,
      4,
      7,
    ]);
  });

  test('reads waiting children from the latest Client segment', () {
    final view = jsonDecode(jsonEncode(fixture())) as Map<String, dynamic>;
    expect(TranscriptIndex(view).waitingOf('primary'), isNull);
    final segments = view['segments']['primary'] as List;
    segments.first['waiting'] = 3;
    expect(TranscriptIndex(view).waitingOf('primary'), isNull);
    segments.last['waiting'] = 2;
    final index = TranscriptIndex(view);
    expect(index.waitingOf('primary'), 2);
    expect(index.waitingOf('first-guide'), isNull);
  });

  test('does not restore rows omitted by Client', () {
    final view = fixture()..['timeline'] = <String>[];
    final index = TranscriptIndex(view);
    expect(index.runs, isNotEmpty);
    expect(index.timeline, isEmpty);
    expect(index.latest, isNull);
  });

  test('keeps queued input separate from joined guidance', () {
    final view = jsonDecode(jsonEncode(fixture())) as Map<String, dynamic>;
    final page = view['snapshot']['page'];
    page['runs'].add({'turn': 'queued', 'kind': 'task', 'status': 'queued'});
    view['timeline'].add('queued');
    view['segments']['queued'] = [
      {
        'inputs': [
          {
            'turn': 'queued',
            'message': {'text': 'A separate task'},
            'canonical': false,
          },
        ],
        'rows': [],
      },
    ];
    final index = TranscriptIndex(view);
    expect(index.timeline.map((run) => run['turn']), ['primary', 'queued']);
    expect(
      index.segmentsOf('primary').expand((segment) => segment.inputs).length,
      3,
    );
    final queued = index.segmentsOf('queued').single;
    expect(queued.inputs.single.turn, 'queued');
    expect(queued.inputs.single.text, 'A separate task');
    expect(queued.inputs.single.canonical, isFalse);
    expect(queued.rows, isEmpty);
  });

  test('stream replacement and reconnect keep the same segments', () {
    final view = fixture();
    final streaming = jsonDecode(jsonEncode(view)) as Map<String, dynamic>;
    (streaming['snapshot']['page']['entries'] as List).removeLast();
    streaming['snapshot']['drafts'] = [
      {
        'id': 'draft',
        'turn': 'primary',
        'author': 'assistant',
        'parts': [
          {'kind': 'text', 'data': 'Streaming answer'},
        ],
      },
    ];
    final streamed = streaming['segments']['primary'][1]['rows'][0];
    streamed['source']['entry'] = 'draft';
    streamed['draft'] = true;
    streamed['part']['data'] = 'Streaming answer';
    final reconnected = jsonDecode(jsonEncode(view)) as Map<String, dynamic>;
    for (final projection in [streaming, view, reconnected]) {
      final index = TranscriptIndex(projection);
      expect(index.timeline.map((run) => run['turn']), ['primary']);
      final segments = index.segmentsOf('primary');
      expect(
        segments.expand((segment) => segment.inputs).map((input) => input.turn),
        ['primary', 'second-guide', 'first-guide'],
      );
      expect(segments.map((segment) => segment.rows.length), [1, 1]);
    }
    expect(
      TranscriptIndex(
        streaming,
      ).segmentsOf('primary').last.rows.single.$3['data'],
      'Streaming answer',
    );
    expect(
      TranscriptIndex(
        reconnected,
      ).segmentsOf('primary').last.rows.single.$3['data'],
      'Current answer',
    );
  });
}
