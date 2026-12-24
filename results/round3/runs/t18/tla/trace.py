import re,sys
s=open(sys.argv[1]+'.out').read().split('\nState ')[1:]
p={}
for x in s:
    d=dict(re.findall(r'/\\ (\w+) = (.*?)(?=\n/\\|\n\n|$)',x,re.S))
    c={k:' '.join(v.split()) for k,v in d.items()}
    print(x.split(':')[0],{k:v for k,v in c.items() if p.get(k)!=v and k in('ev','phase','gen','last','mpc','starts','readyOK','procFail','ctxDone','completed')})
    p=c
