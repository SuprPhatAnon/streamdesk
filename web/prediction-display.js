"use strict";
const predictionView = {
 active: p => !!p && ["ACTIVE","LOCKED"].includes(p.status),
 visible(p,now) { return this.active(p) || (!!p && ["RESOLVED","CANCELED"].includes(p.status) && now-Date.parse(p.ended_at)<15000); },
 percentages(outcomes) {
  const points=outcomes.map(o=>Math.max(0,Number(o.channel_points)||0)),total=points.reduce((a,b)=>a+b,0);
  if(!total)return points.map(()=>0);
  const exact=points.map(v=>v/total*100),rounded=exact.map(Math.floor);
  const order=exact.map((v,i)=>({i,remainder:v-rounded[i]})).sort((a,b)=>b.remainder-a.remainder);
  for(let i=0,left=100-rounded.reduce((a,b)=>a+b,0);i<left;i++)rounded[order[i].i]++;
  return rounded;
 },
 caption(p,now) {
  if(p.status==="ACTIVE") {
   const remaining=Math.max(0,Math.ceil((Date.parse(p.created_at)+p.prediction_window*1000-now)/1000));
   return remaining?`Entries close in ${Math.floor(remaining/60)}:${String(remaining%60).padStart(2,"0")}`:"Entries closing…";
  }
  if(p.status==="LOCKED")return "Locked · awaiting result";
  if(p.status==="CANCELED")return "Canceled · points refunded";
  if(p.status==="RESOLVED")return "Winner: "+(p.outcomes.find(o=>o.id===p.winning_outcome_id)?.title||"Resolved");
  return "";
 },
 render(root,p,now) {
  const signature=JSON.stringify(p);
  if(root.dataset.prediction!==signature) {
   root.dataset.prediction=signature;root.replaceChildren();
   if(p){
    const make=(tag,cls,text)=>{const el=document.createElement(tag);el.className=cls;if(text!==undefined)el.textContent=text;return el};
    const title=make("div","prediction-title",p.title),caption=make("div","prediction-caption"),bar=make("div","prediction-bar"),legend=make("div","prediction-legend");
    bar.setAttribute("role","img");const percentages=this.percentages(p.outcomes);
    bar.setAttribute("aria-label",p.outcomes.map((o,i)=>o.title+": "+percentages[i]+"%").join(", "));
    const palette=["#4287f5","#ec4899","#a78bfa","#34d399","#fbbf24","#fb923c","#22d3ee","#f87171","#a3e635","#e879f9"];
    p.outcomes.forEach((o,i)=>{
     const color=palette[i%palette.length],segment=make("span","prediction-segment");
     segment.style.width=percentages[i]+"%";segment.style.background=color;
     segment.textContent=percentages[i]>=8?percentages[i]+"%":"";
     const label=make("span","prediction-label",`${o.title} ${percentages[i]}%`);
     label.style.setProperty("--outcome-color",color);
     if(o.id===p.winning_outcome_id)label.classList.add("winner");
     bar.append(segment);legend.append(label);
    });
    if(!p.outcomes.some(o=>o.channel_points>0))bar.append(make("span","prediction-empty","Waiting for points"));
    root.append(title,caption,bar,legend);
   }
  }
  const caption=root.querySelector(".prediction-caption");if(caption)caption.textContent=this.caption(p,now);
 }
};
