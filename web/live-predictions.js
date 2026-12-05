"use strict";
let predictionBusy=false,predictionSelection="";
function renderPredictions(){
 const state=control.prediction||{},p=state.current,active=predictionView.active(p);
 const known=state.updatedAt&&Date.parse(state.updatedAt)>0;
 $("prediction-status").textContent=p?(p.status==="ACTIVE"?"Open":p.status==="LOCKED"?"Locked":p.status==="RESOLVED"?"Resolved":"Canceled"):"No prediction";
 $("prediction-error").textContent=state.error||(!known?"Loading predictions…":"");
 predictionView.render($("live-prediction"),p,Date.now()+offset);
 $("prediction-new").hidden=active;
 $("prediction-actions").hidden=!active;
 $("prediction-create").disabled=predictionBusy||active||!known||!!state.error;
 $("prediction-lock").disabled=predictionBusy||p?.status!=="ACTIVE"||!!state.error;
 $("prediction-cancel").disabled=predictionBusy||!active||!!state.error;
 const select=$("prediction-winner"),signature=JSON.stringify([p?.id,p?.outcomes.map(o=>[o.id,o.title])]);
 if(predictionSelection!==signature){
  predictionSelection=signature;select.replaceChildren(new Option("Choose winning outcome",""));
  for(const outcome of p?.outcomes||[])select.append(new Option(outcome.title,outcome.id));
 }
 select.disabled=predictionBusy||!active;
 $("prediction-resolve").disabled=predictionBusy||!active||!select.value||!!state.error;
 $("prediction-refresh").disabled=predictionBusy;
}
async function predictionAction(status){
 const p=control.prediction?.current;if(!p)return;
 const winner=$("prediction-winner").value;
 if(status==="RESOLVED"&&!confirm("Resolve “"+p.title+"” with winner “"+p.outcomes.find(o=>o.id===winner)?.title+"” and award the points?"))return;
 if(status==="CANCELED"&&!confirm("Cancel “"+p.title+"” and refund all points?"))return;
 predictionBusy=true;renderPredictions();
 try{control.prediction=await api("/api/predictions/"+encodeURIComponent(p.id),"PATCH",{status,winningOutcomeId:status==="RESOLVED"?winner:""});notify(status==="LOCKED"?"Prediction locked.":status==="RESOLVED"?"Prediction resolved.":"Prediction canceled and points refunded.");}
 catch(e){notify(e.message,true)}
 finally{predictionBusy=false;renderPredictions()}
}
$("prediction-form").onsubmit=async event=>{
 event.preventDefault();if($("prediction-create").disabled)return;
 predictionBusy=true;renderPredictions();
 try{
  control.prediction=await api("/api/predictions","POST",{title:$("prediction-title").value.trim(),outcomes:$("prediction-outcomes").value.split("\n").map(s=>s.trim()).filter(Boolean),seconds:Number($("prediction-seconds").value)});
  $("prediction-new").open=false;notify("Prediction started.");
 }catch(e){notify(e.message,true)}
 finally{predictionBusy=false;renderPredictions()}
};
$("prediction-lock").onclick=()=>predictionAction("LOCKED");
$("prediction-cancel").onclick=()=>predictionAction("CANCELED");
$("prediction-resolve").onclick=()=>predictionAction("RESOLVED");
$("prediction-winner").onchange=renderPredictions;
$("prediction-refresh").onclick=async()=>{predictionBusy=true;renderPredictions();try{control.prediction=await api("/api/predictions")}catch(e){notify(e.message,true)}finally{predictionBusy=false;renderPredictions()}};
