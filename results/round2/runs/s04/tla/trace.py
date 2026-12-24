# compact view of a TLC error trace: action plus changed variables
import re,sys
for f in sys.argv[1:]:
    print('##',f); prev={}
    for b in re.split(r'\nState \d+: ',open(f).read())[1:]:
        head=b.split('\n',1)[0]; act=re.match(r'<(.*?) line',head); body=re.split(r'\n\n',b.split('\n',1)[1])[0]
        cur={m[0]:re.sub(r'\s+',' ',m[1]) for m in re.findall(r'/\\ (\w+) = (.*?)(?=\n/\\ |\Z)',body,re.S)}
        d=[f'{k}={v}' for k,v in cur.items() if prev and prev.get(k)!=v and k not in('run','n','budget','last','cref','lock')]
        print(' ',act[1] if act else 'Init','|',' '.join(d)[:230]); prev=cur
