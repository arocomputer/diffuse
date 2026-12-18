"""One loopback-only scripted review of the synthetic arithmetic fixture."""
import json
import time
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

class Reviewer(BaseHTTPRequestHandler):
    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers['Content-Length'])))
        request = json.JSONDecoder().raw_decode(body['messages'][1]['content'])[0]['request']
        path = 'scripts/smoke/arithmetic.txt'
        assert request['changed_files'] == [path]
        lines = Path(path).read_text().splitlines()
        if 'wait' in lines:
            time.sleep(80)
        correct = 'return a + b' in lines
        expression = 'return a + b' if correct else 'return a - b'
        evidence = dict(path=path, line=lines.index(expression)+1, evidence=expression)
        calls = []
        def call(name, **args):
            calls.append(dict(id='c'+str(len(calls)),type='function',function=dict(name=name,arguments=json.dumps(args))))
        if request.get('already_reported'):
            call('recheck',index=1,status='fixed' if correct else 'persists',**evidence,
                 reason='The sum now uses addition.' if correct else 'The sum still subtracts its second argument.')
        elif not correct:
            call('report',side='head',**evidence,support=None,severity='P1',title='The sum subtracts its second argument',
                 body='In the synthetic example, sum(3, 2) returns 1 instead of 5.')
        call('finish',outcome='completed',reason='',new_findings=int(bool(calls) and calls[0]['function']['name']=='report'),
             title='Exercise GitHub review delivery',summary='This change updates a synthetic arithmetic example.')
        data = dict(choices=[dict(finish_reason='tool_calls',delta=dict(role='assistant',content='',tool_calls=calls))])
        self.send_response(200)
        self.send_header('Content-Type','text/event-stream')
        self.end_headers()
        self.wfile.write(('data: '+json.dumps(data)+'\n\ndata: [DONE]\n\n').encode())

HTTPServer(('127.0.0.1',18393), Reviewer).serve_forever()
