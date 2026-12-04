'use strict';
const byId=id=>document.getElementById(id);
const form=byId('form'),dialog=byId('dialog');
let runs=[], selected='', key='', busy=false;
const words={queued:'En file',pending:'À préparer',collecting:'Collecte',waiting_for_space:'Attente d’espace',running:'En cours',processing:'Comparaison',completed:'Terminé',failed:'En erreur'};
function element(tag,text,cls){const node=document.createElement(tag);if(text!=null)node.textContent=text;if(cls)node.className=cls;return node}
function button(text,action){const b=element('button',text,'quiet');b.type='button';b.onclick=action;return b}
function pill(state){return element('span',words[state]||state,'pill '+state)}
async function api(url,options){const res=await fetch(url,options);if(!res.ok){const msg=await res.text();let detail;try{detail=JSON.parse(msg).message}catch{}throw Error(detail||'HTTP '+res.status)}return res.json()}

function alertUser(message){byId('alert').hidden=!message;byId('alert').textContent=message}
function render(){
 byId('total').textContent=runs.length;byId('finished').textContent=runs.filter(r=>r.state==='completed').length;byId('errors').textContent=runs.filter(r=>r.state==='failed').length;byId('active').textContent=runs.filter(r=>!['completed','failed'].includes(r.state)).length;
 const term=byId('search').value.toLocaleLowerCase(), type=byId('type').value;
 const list=runs.filter(r=>(!type||r.mode===type)&&[r.campaign,r.iteration,r.label,r.reference_env,r.candidate_env,r.id].join(' ').toLocaleLowerCase().includes(term));
 const rows=list.map(r=>{const tr=element('tr');const td=element('td');td.append(element('strong',r.campaign||r.label||'Run ad hoc'),element('small',[r.iteration,r.campaign?r.label:''].filter(Boolean).join(' · ')||'Ad hoc'));const status=element('td');status.append(pill(r.state));const actions=element('td');actions.append(button('Ouvrir',()=>{selected=r.id;byId('reportPanel').hidden=true;renderDetail();byId('detail').scrollIntoView({block:'start'})}));tr.append(td,element('td',r.reference_env+' → '+r.candidate_env),status,element('td',new Date(r.created).toLocaleString('fr-FR')),actions);return tr});
 byId('rows').replaceChildren(...rows);byId('empty').hidden=rows.length>0;renderDetail()
}
function renderDetail(){const r=runs.find(x=>x.id===selected);byId('detail').hidden=!r;if(!r)return;
 byId('detailTitle').textContent=r.campaign||r.label||'Run ad hoc';byId('meta').textContent=[r.iteration,r.label,r.reference_env+' → '+r.candidate_env,r.id,r.note].filter(Boolean).join(' · ');
 byId('tasks').replaceChildren(...r.tasks.map(t=>{const row=element('div',null,'task');row.append(element('strong',t.motor),pill(t.state),element('span',[t.verdict,t.note].filter(Boolean).join(' · ')));if(t.state==='completed')row.append(button('Rapport détaillé',async()=>{try{const report=await api('/v1/reports/'+t.id);if(selected!==r.id)return;showReport(report)}catch(e){alertUser(e.message)}}));return row}))
}
async function load(){if(busy)return;busy=true;try{runs=await api('/v1/runs');render();alertUser('');byId('sync').textContent='Actualisé à '+new Date().toLocaleTimeString('fr-FR')}catch(e){alertUser(e.message)}finally{busy=false}}
function mode(){const release=form.elements.mode.value==='release';byId('release').hidden=!release;byId('adhoc').hidden=release;form.elements.campaign.required=release;form.elements.iteration.required=release}
byId('new').disabled=true;
async function init(){try{const c=await api('/v1/catalog');for(const name of ['reference_env','candidate_env'])for(const env of c.environments)form.elements[name].add(new Option(env,env));form.elements.candidate_env.value='Hom1';for(const m of c.comparators){const l=element('label');const i=element('input');i.type='checkbox';i.name='motor';i.value=m;i.checked=true;l.append(i,document.createTextNode(m));byId('choices').append(l)}for(const [m,url] of Object.entries(c.viewers||{})){const a=element('a','Interface '+m);a.href=url;a.target='_blank';a.rel='noopener';byId('viewers').append(a)}byId('new').disabled=false;await load();setInterval(()=>{if(!document.hidden)load()},5000)}catch(e){alertUser(e.message)}}
byId('repeat').onclick=()=>{
 const r=runs.find(x=>x.id===selected);if(!r)return;
 for(const k of ['mode','campaign','iteration','label','reference_env','candidate_env'])form.elements[k].value=r[k]||'';
 form.elements.sequential.checked=r.sequential;
 for(const input of byId('choices').querySelectorAll('input'))input.checked=r.comparators.includes(input.value);
 byId('new').click()
};
byId('new').onclick=()=>{key=crypto.randomUUID();byId('formError').textContent='';mode();dialog.showModal()};byId('cancel').onclick=()=>dialog.close();byId('closeDetail').onclick=()=>{selected='';renderDetail()};byId('search').oninput=render;byId('type').onchange=render;form.elements.mode.onchange=mode;
form.onsubmit=async ev=>{ev.preventDefault();const f=new FormData(form);const data=Object.fromEntries(['mode','campaign','iteration','label','reference_env','candidate_env'].map(k=>[k,f.get(k)]));data.comparators=f.getAll('motor');data.sequential=f.has('sequential');byId('submit').disabled=true;
 try{const r=await api('/v1/runs',{method:'POST',headers:{'Content-Type':'application/json','Idempotency-Key':key,'X-TNR-UI':'1'},body:JSON.stringify(data)});dialog.close();selected=r.id;byId('reportPanel').hidden=true;await load()}catch(e){byId('formError').textContent=e.message}finally{byId('submit').disabled=false}};
init();

function showReport(report){
 const panel=byId('reportPanel'),box=byId('reportRows');
 box.replaceChildren();panel.hidden=false;
 byId('report').textContent=JSON.stringify(report,null,2);
 const entries=report && typeof report==='object'?Object.entries(report):[];
 const fields=entries.filter(([,v])=>v===null||typeof v!=='object');
 for(const [key,value] of fields){const row=element('p',null,'fact');row.append(element('strong',key),element('span',String(value)));box.append(row)}
 const arrays=Array.isArray(report)?[['Résultats',report]]:entries.filter(([,v])=>Array.isArray(v));
 for(const [name,items] of arrays){
  if(!items.length)continue;
  box.append(element('h4',name+' · '+items.length));
  const table=element('table'), cols=Array.from(new Set(items.slice(0,100).flatMap(x=>x&&typeof x==='object'?Object.keys(x):['Valeur']))).slice(0,10);
  const head=element('tr');for(const col of cols)head.append(element('th',col));table.append(head);
  for(const item of items.slice(0,100)){const row=element('tr');for(const col of cols){const val=item&&typeof item==='object'?item[col]:item;row.append(element('td',typeof val==='object'?JSON.stringify(val):String(val??'')))}table.append(row)}
  box.append(table);if(items.length>100)box.append(element('p','100 premières lignes affichées. Le JSON contient le rapport complet.'))
 }
 panel.querySelector('details').open=fields.length===0&&arrays.length===0;
 panel.scrollIntoView({block:'nearest'})
}
