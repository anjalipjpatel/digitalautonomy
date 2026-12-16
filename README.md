# Digital Autonomy
Assisted Financial Management for the Digital Age.

This project is for the 3rd Year Dissertation project 2026/27 for the Course BSc Computer Science with Industrial Experience at The University of Manchester.

Developed By: anjali.patel-3@student.manchester.ac.uk

Supervised By: Dr Bijan Parsia

## Overview
Being stripped of financial independence you once had relied on your entire life is the reality for more and more older adults (OAs) in the UK. With apps always changing, and banking organisations not keeping OAs in mind when making organisational decisions - such as closing more and more physical branches - users are forced to migrate to banking apps which are unsuitable for their needs.
Therefore, they rely on their social network to maintain any financial autonomy - but with 2.4 million OAs in the UK having limited internet use, they are vulnerable to digital exclusion (and more worryingly financial exclusion in the process).

This project introduces a middleware layer designed to be integrated with the presently used Open Banking system; addressing existing gaps to integrate proxy delegation allowing trusted users to assist and monitor transactions remotely without the user losing autonomy. Current finanical systems operate on a rigid, single-user model offering no middle ground between total independence and complete surrender of control. 

The project proposes that, by trading off some existing requirements in the Open Banking implementation for this specific use case, we can viably support OAs in a controlled and safe manner to prevent digital and financial exclusion. This is in contrast to current workarounds used by which OAs provide the login credentials and hands over the 'keys to the castle' which is both dangerous and against the bank ToS.

## Value of Project
Open Banking is a (relatively) new protocol in the FinTech sector developed with the intention of promoting innovation to prevent market dominance by large banks. However, the system employs a binary 'all or nothing' model, with no delegation mechanism integrated at this stage.

With a current Open Banking payment flow you must first initate a payment, and then head over to the core bank's website/service to authenticate (this is known as Strong Customer Authentication (SCA)). For OAs or other vulnerable users, the cognitive load required for this is high and they often struggle context switching between apps to do so. Hence, this leads to uncontrolled password sharing - sometimes with complete strangers.

This solution implements a prototype delgation rules engine, capable of taking an initiated payment request and handling the authoriation flows for approval rather than hitting the SCA authentication APIs in Open Banking. Coming at a cost of sacrificing SCA in the implementation, this is justified by the fact that uncontrolled password sharing and illegal account access is inherently more dangerous than contained, defined in-app delegation systems. 

Note, that this prototype does omit the mechanisms to securely login/authenticate a user. It can be taken as future work, as it is outside the core scope of the project - for now, this work utilises a simple login system.


## Tooling Choices
Various languages and tools have been leveraged for the development of this prototype, which are listed below.

### Golang (Go)
Used for the backend services of the application - accomodating a microservices architecture well whilst becoming the industry-standard language for FinTech development with organisations such as Monzo leveraging it for their systems.

### React and Typescript
Used for the Frontend page prototype - contain many installable components for easy frontend development.

### Shadcn
Shadcn is the open-source UI component library used for React/Typescript development. Enabling manipulation of code directly within the repository, it allows making changes to accomodate the needs of the project easy whilst already conforming to many accessiblity standards.

### Cedar
Cedar is the project's runtime evaluator providing automated reasoning. It is an open-source, declarative authorisation policy language designed to decouple application access control (RBAC) from the logic of the application itself. 

The Cedar Symbolic Compiler has been used to translate cedar policies and schemas into formally verifiable mathematical formulas to validate various aspects of the delegation system rules. This is implemented via Rust.

### Postgres SQL
Postgres was used for the backend Database. The focus of this project was not on data storage mechanisms inherently, therefore the features of Postgres via localhost were plenty for this case. In the future, if the application were to scale, an argument could be made for a NoSQL distributed cloud service provider.

### GitHub
GitHub was leveraged for version control and state management, alongside tracking the project status and remaining tasks.

### Docker
Docker enabled local development and testing of the various microservices in the architecture. This allowed the project to keep a seperation of concerns between the services - and accomodates well for a future scalable deployment.


## DB Schema
![Database ER Diagram](docs/database_ER_digram.png)


## Delegation Engine Evaluation Branches (Cedar)
![Cedar Evaluation Branches](policies/Cedar_Decision_Flow.png)

There are 4 authorisation outcomes from this flow:
- ALLOW: checks pass, payment proceeds.
- BLOCK: permissions or cap failed, payment blocked.
- REQUIRE_PRIMARY_APPROVAL: delegate initated payment exceeds threshold, pause payment for primary approval.
- REQUIRE_DELEGATE_APPROVAL: primary initiated payment paused for delegate approval.

## Open Banking Integration Note
A local mock has been utilised in place of the real system - which requires FCA approval to use. This acts as the 'branch out' point from the proposed middleware layer - where future work woudl connect the Open Banking service to the defined rules engine. Naturally, at this stage, it is infeasible to handle the OAuth, PSU redirect flows, etc that Open Banking has due to a lack of access.


## Future Work (out of scope of dissertation)
There are various aspects of this project which, given more time, could be explored further and developed upon this project. These include:
- Mobile App Development - OAs typically have more usage and understanding of mobile phones rather than laptops.
- SAML integration (e.g: Google) - reduces cognitive load of remembering an additional set of logins.
- Open Banking Integration - requires FCA approval.
