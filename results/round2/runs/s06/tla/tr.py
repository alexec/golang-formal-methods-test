import re,sys
# condense a TLC trace: phase / queue / pcs per state
for f in sys.argv[1:]:
    s=open(f).read(); print('==',f)
    for b in re.split(r'\nState ',s)[1:]:
        g=lambda v:(re.search(r'/\\ %s = (.*?)(?=\n/\\|\n\n|\Z)'%v,b,re.S) or [0,''])[1]
        c=lambda t:re.sub(r'\s+',' ',t)
        q=re.findall(r'\[t \|-> "(\w*)", k \|-> "(\w+)"\]|\[k \|-> "(\w+)", t \|-> "(\w*)"\]',c(g('q')))
        q=[(a or d)+':'+(k or e) for a,k,e,d in q]
        runs=re.findall(r'pc \|-> "(\w+)", c \|-> (\w+), ok \|-> \w+, rp \|-> "(\w+)", lp \|-> "(\w+)"',c(g('runs')))
        print(b.split(':')[0],c(g('phase')),'gen',c(g('gen')),'n',c(g('n')),'ctx',g('ctxDone'),g('result'),'runs',[r[0]+('*' if r[1]=='TRUE' else '')+'/'+r[2]+'/'+r[3] for r in runs if r[0]!='none'],'q',' '.join(q))
