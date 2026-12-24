# compact view of a TLC trace: action, phases, evq, main
import re,sys
for m in sys.argv[1:]:
    s=open(f'out/{m}.txt').read(); print('##',m)
    for b in re.split(r'\nState (?=\d+: )',s)[1:]:
        h=b.split('\n')[0]; g=lambda k:(re.search(r'/\\ '+k+r' = (.*?)(?=\n/\\|\n\n|\Z)',b,re.S) or [0,''])[1].replace('\n','')
        print(re.sub(r' line.*','',h),'|',g('phase'),'|',g('evq'),'| pc',g('pc'),'| g',g('g'),g('main'))
