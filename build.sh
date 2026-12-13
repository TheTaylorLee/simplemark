# Notes for the developer agent ignore everything below this line.
docker build -t simplemark:test .
docker run --name simplemark-test --network talnet -p 2222:8090 -v /home/taylor/github/simplemark/data:/data simplemark:test
docker stop simplemark-test
docker rm simplemark-test