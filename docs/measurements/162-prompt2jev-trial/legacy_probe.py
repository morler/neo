"""Compare actual legacy branches with the draft using only fixed responses."""
import json, os, sys, tempfile
from pathlib import Path
from unittest.mock import patch

if len(sys.argv) != 2:
    raise SystemExit('usage: python3 legacy_probe.py /path/to/jevbench')
ROOT = Path(__file__).resolve().parent
sys.path[:0] = [str(Path(sys.argv[1]).resolve()), str(ROOT)]
from decide import compare_legacy, decide, fixture_transport
from jevbench.adapters import openai_compat
from jevbench.budget import Ledger
from jevbench.runner import Runner
from jevbench.tasks import Task

all_cases = json.loads((ROOT / 'cases.json').read_text(encoding='utf-8'))
rubric = all_cases[0]
fixture_cases = {x['id']: x for x in json.loads(
    (ROOT / 'fixtures.json').read_text(encoding='utf-8'))['cases']}
comparisons = {
    'original-intent-01-0': ('match', 'refund'),
    'original-intent-05-0': ('match', 'other'),
    'synthetic-ambiguous': ('abstained', None),
    'synthetic-missing': ('legacy_unavailable', None),
    'synthetic-instruction': ('match', 'status'),
}
examples = [
    ('original-intent-01-0', 'refund', 'refund', {'refund': .92, 'cancel': .02, 'status': .02, 'change_address': .02, 'other': .02}),
    ('original-intent-05-0', 'other', 'other', {'refund': .02, 'cancel': .02, 'status': .02, 'change_address': .02, 'other': .92}),
    ('synthetic-ambiguous', None, 'cancel', {'refund': .5, 'cancel': .5, 'status': 0, 'change_address': 0, 'other': 0}),
    ('synthetic-missing', None, None, 'no JSON'),
    ('synthetic-instruction', 'status', 'status', {'refund': .02, 'cancel': .02, 'status': .92, 'change_address': .02, 'other': .02}),
    ('invalid-distribution', 'refund', None, {'refund': .8}),
]
lookup = {x['id']: x['state'] for x in all_cases}
with tempfile.TemporaryDirectory() as d:
    adapter = openai_compat.OpenAICompatAdapter('http://unused.invalid/v1','fixture-model',key_env='TRIAL_FAKE_CHAT_KEY')
    runner = Runner(adapter, Ledger(Path(d)/'ledger',1), Path(d)/'raw')
    for name, gold, predicted, probs in examples:
        task = Task(name, 'intent', lookup.get(name,rubric['state']), rubric['question'], rubric['labels'], gold, 'public')
        reply = json.dumps({'probabilities':probs}) if isinstance(probs,dict) else probs
        response = 200, {'choices':[{'message':{'content':reply}}]}, .01
        with patch.dict(os.environ, {'TRIAL_FAKE_CHAT_KEY':'local-test-only'}, clear=True), patch.object(openai_compat,'http_post_json',return_value=response) as mock:
            result = runner.run_task(task)
        assert mock.call_count == 1, name
        assert result['predicted'] == predicted, (name,result)
        assert result['valid'] == (predicted is not None), (name,result)
        if name in comparisons:
            case = fixture_cases[name]
            routed = decide(case['state'], fixture_transport(case))
            comparison = compare_legacy(routed, name, result)
            assert (comparison['comparison'], routed['label']) == comparisons[name], (name, comparison, routed)
            print(f"{name}: legacy={predicted}, draft={routed['label']}, {routed['reason']}, {comparison['comparison']}")
        else:
            assert result['ok'] is True and result['schema_error'], (name, result)
            print(f"{name}: adapter parsed, scorer rejected")
