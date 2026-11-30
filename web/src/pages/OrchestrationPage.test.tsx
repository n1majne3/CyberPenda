import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { OrchestrationPage } from "./OrchestrationPage";

afterEach(()=>{cleanup();vi.restoreAllMocks()});
const project={id:"project-1",name:"Acme External",description:"",kind:"pentest",blackboard_protocol:"fgs",scope:{},defaults:{},created_at:"",updated_at:""};
const gate={id:"gate-1",project_id:"project-1",asset_id:"asset-1",action:"test",reason:"first test",status:"pending",requested_by_kind:"runtime",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z",asset_value:"example.com",asset_type:"root_domain",scope_status:"in_scope"};
const attention={items:[{id:"attention-1",project_id:"project-1",kind:"gate_decision",source_id:"gate-1",title:"Asset gate: test",summary:"first test",status:"open",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z",gate}]};
const run={id:"run-1",project_id:"project-1",objective:"Coordinate web work",status:"open",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z"};
const task={id:"orch-task-1",project_id:"project-1",run_id:"run-1",title:"Test example.com",spec:"",status:"ready",depends_on:[],asset_ids:["asset-1"],gate_action:"test",result_summary:"",created_at:"2026-01-01T00:00:00Z",updated_at:"2026-01-01T00:00:00Z"};
function renderPage(){return render(<MemoryRouter initialEntries={["/projects/project-1/orchestration"]}><Routes><Route path="/projects/:projectId/orchestration" element={<OrchestrationPage/>}/></Routes></MemoryRouter>)}
function mockOrchestration(decided=false){return vi.fn(async(input:RequestInfo|URL,init?:RequestInit)=>{const url=String(input);const json=(body:unknown,status=200)=>new Response(JSON.stringify(body),{status,headers:{"Content-Type":"application/json"}});
 if(init?.method==="POST"&&url.includes("/decision"))return json({...gate,status:"approved"});
 if(url.includes("/orchestration/attention"))return json(decided?{items:[]}:attention);
 if(url.includes("/orchestration/runs/run-1/tasks"))return json({tasks:[task]});
 if(url.includes("/orchestration/runs"))return json({runs:[run]});
 if(url.includes("/orchestration/dispatches"))return json({dispatches:[]});
 if(url.includes("/orchestration/gates"))return json({gates:[decided?{...gate,status:"approved"}:gate]});
 if(url.includes("/orchestration/messages"))return json({messages:[]});
 if(url.endsWith("/api/projects/project-1/tasks"))return json([]);
 if(url.includes("/dashboard"))return json({counts:{}});
 if(url.endsWith("/api/projects/project-1"))return json(project);
 return json({error:"not found"},404)})}
describe("OrchestrationPage",()=>{
 it("shows a pending Asset Gate in Needs you and approves it",async()=>{const user=userEvent.setup();let decided=false;vi.stubGlobal("fetch",vi.fn(async(input:RequestInfo|URL,init?:RequestInit)=>{if(init?.method==="POST"&&String(input).includes("/decision"))decided=true;return mockOrchestration(decided)(input,init)}));
  renderPage();expect(await screen.findByText("Asset gate: test")).toBeInTheDocument();expect(screen.getByText(/example\.com · test · Scope status in_scope/)).toBeInTheDocument();expect(screen.getByText("Test example.com")).toBeInTheDocument();
  await user.click(screen.getByRole("button",{name:"Approve"}));expect(await screen.findByText("Gate approved")).toBeInTheDocument();expect(decided).toBe(true);expect(screen.getByText("Nothing needs you")).toBeInTheDocument()});
 it("creates an Orchestration Run from the Project UI",async()=>{const user=userEvent.setup();const posts:unknown[]=[];vi.stubGlobal("fetch",vi.fn(async(input:RequestInfo|URL,init?:RequestInit)=>{const url=String(input);if(init?.method==="POST"&&url.endsWith("/runs")){posts.push(JSON.parse(String(init.body)));return new Response(JSON.stringify(run),{status:201,headers:{"Content-Type":"application/json"}})}return mockOrchestration()(input,init)}));
  renderPage();await user.type(await screen.findByLabelText("Run objective"),"Coordinate recon");await user.click(screen.getByRole("button",{name:"Create"}));expect(await screen.findByText("Run created")).toBeInTheDocument();expect(posts).toEqual([{objective:"Coordinate recon"}])});
});
